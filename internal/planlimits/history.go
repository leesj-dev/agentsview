package planlimits

import (
	"context"
	"regexp"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/money"
)

// Whether a history carries the tokens and cost behind its readings.
const (
	// UsageIncluded: windows and slots carry tokens and cost.
	UsageIncluded = "included"
	// UsageAvailable: usage can be read but was not asked for.
	UsageAvailable = "available"
	// UsageMultipleAccounts: the archive does not record which account a
	// session ran on, so usage cannot be split between a provider's accounts.
	UsageMultipleAccounts = "multiple_accounts"
	// UsageUnsupported: the provider's agents, the models the resource
	// covers, or its window are not known.
	UsageUnsupported = "unsupported"
)

const (
	weeklyHistoryDays   = 28
	shortHistoryHours   = 48
	weeklyHistorySlotHr = 12
)

// Amount is the usage recorded in the archive for part of a window.
type Amount struct {
	Tokens int
	Cost   money.Money
}

// HistorySlot is one bar of the history: the last reading fetched in
// [Start, End). Percent is nil when nothing was fetched in it.
type HistorySlot struct {
	Start, End time.Time
	ReadAt     time.Time
	Percent    *float64
	// Usage counts from the start of the reading's window to ReadAt.
	Usage *Amount
}

// HistoryWindow is one limit window that has a reading in the history.
type HistoryWindow struct {
	// Start and ResetsAt are zero when the source reported no reset time.
	Start, ResetsAt time.Time
	// ReadAt and Percent are the window's last reading.
	ReadAt  time.Time
	Percent float64
	Current bool
	// Usage counts from Start to ReadAt, the span Percent covers.
	Usage *Amount
}

// History is the stored readings of one resource over a fixed range: 28 days
// in half-day slots for weekly windows, 48 hours in hourly slots for shorter
// ones.
type History struct {
	WindowSeconds int64
	Usage         string
	Slots         []HistorySlot
	Windows       []HistoryWindow
}

// readingWindow is a run of readings with no reset between them.
type readingWindow struct {
	start, resetsAt time.Time
	readings        []db.PlanLimitSample
}

// History returns the readings of one resource, with slots aligned to loc.
// withUsage also reads the tokens and cost behind them, which scans message
// rows; it has no effect when Usage says they cannot be attributed.
func (s *Service) History(
	ctx context.Context, accountID, resource string, loc *time.Location, withUsage bool,
) (History, error) {
	samples, err := s.store.ListPlanLimitSamples(ctx, accountID, resource)
	if err != nil {
		return History{}, err
	}
	now := s.now()
	h, windows := buildHistory(samples, now, loc)
	if len(h.Windows) == 0 {
		h.Usage = UsageUnsupported
		return h, nil
	}
	kind := providerKind(accountID)
	agents := providerAgents[kind]
	covers, known := resourceModels(resource)
	if agents == "" || !known || h.WindowSeconds <= 0 {
		h.Usage = UsageUnsupported
		return h, nil
	}
	accounts, err := s.store.CountSampledPlanLimitAccounts(ctx, kind, h.Slots[0].Start)
	if err != nil {
		return History{}, err
	}
	if accounts > 1 {
		h.Usage = UsageMultipleAccounts
		return h, nil
	}
	h.Usage = UsageAvailable
	if !withUsage {
		return h, nil
	}
	if err := s.addUsage(ctx, &h, windows, agents, covers); err != nil {
		return History{}, err
	}
	h.Usage = UsageIncluded
	return h, nil
}

// buildHistory lays the samples of one resource out in slots ending at now.
// The returned windows match h.Windows by index.
func buildHistory(
	samples []db.PlanLimitSample, now time.Time, loc *time.Location,
) (History, []readingWindow) {
	h := History{Slots: []HistorySlot{}, Windows: []HistoryWindow{}}
	var readings []db.PlanLimitSample
	for _, sample := range samples {
		if pct, ok := samplePercent(sample); ok && !sample.FetchedAt.After(now) {
			sample.Used = &pct
			readings = append(readings, sample)
			if sample.WindowSeconds > 0 {
				h.WindowSeconds = sample.WindowSeconds
			}
		}
	}
	if len(readings) == 0 {
		return h, nil
	}
	h.Slots = historySlots(now, loc, h.WindowSeconds)

	var windows []readingWindow
	at := 0
	for _, w := range splitWindows(readings, time.Duration(h.WindowSeconds)*time.Second) {
		last := w.readings[len(w.readings)-1]
		if last.FetchedAt.Before(h.Slots[0].Start) {
			continue
		}
		for _, r := range w.readings {
			if r.FetchedAt.Before(h.Slots[0].Start) {
				continue
			}
			for !r.FetchedAt.Before(h.Slots[at].End) {
				at++
			}
			h.Slots[at].ReadAt, h.Slots[at].Percent = r.FetchedAt, r.Used
		}
		windows = append(windows, w)
		h.Windows = append(h.Windows, HistoryWindow{
			Start: w.start, ResetsAt: w.resetsAt,
			ReadAt: last.FetchedAt, Percent: *last.Used,
		})
	}
	if n := len(h.Windows); n > 0 {
		w := &h.Windows[n-1]
		w.Current = w.ResetsAt.IsZero() || now.Before(w.ResetsAt)
	}
	return h, windows
}

func historySlots(now time.Time, loc *time.Location, windowSeconds int64) []HistorySlot {
	local := now.In(loc)
	var bounds []time.Time
	if windowSeconds >= WeeklyWindowSeconds {
		for day := -weeklyHistoryDays + 1; day <= 1; day++ {
			for hour := 0; hour < 24; hour += weeklyHistorySlotHr {
				bounds = append(bounds, time.Date(
					local.Year(), local.Month(), local.Day()+day, hour, 0, 0, 0, loc))
			}
		}
	} else {
		hour := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, loc)
		// A repeated daylight-saving hour resolves to one of its two
		// instants; step forward when it chose the earlier one.
		for !now.Before(hour.Add(time.Hour)) {
			hour = hour.Add(time.Hour)
		}
		for i := -shortHistoryHours + 1; i <= 1; i++ {
			bounds = append(bounds, hour.Add(time.Duration(i)*time.Hour))
		}
	}
	var slots []HistorySlot
	for i := 0; i+1 < len(bounds) && !bounds[i].After(now); i++ {
		slots = append(slots, HistorySlot{Start: bounds[i], End: bounds[i+1]})
	}
	return slots
}

// splitWindows groups readings in fetch order at every reset. A source may
// report a reset time that slides along while nothing is used, so a reading
// of zero belongs to the window that follows it.
func splitWindows(readings []db.PlanLimitSample, length time.Duration) []readingWindow {
	var out []readingWindow
	begin := 0
	for i := 1; i <= len(readings); i++ {
		if i < len(readings) &&
			(*readings[i-1].Used == 0 || !resetBetween(readings[i-1], readings[i])) {
			continue
		}
		w := readingWindow{readings: readings[begin:i]}
		w.resetsAt = w.readings[len(w.readings)-1].ResetsAt
		if !w.resetsAt.IsZero() && length > 0 {
			w.start = w.resetsAt.Add(-length)
			// Never reach back into readings of the window before.
			if begin > 0 && w.start.Before(readings[begin-1].FetchedAt) {
				w.start = readings[begin-1].FetchedAt
			}
		}
		out = append(out, w)
		begin = i
	}
	return out
}

// addUsage fills in the tokens and cost used up to every slot's reading and
// every window's last reading.
func (s *Service) addUsage(
	ctx context.Context, h *History, windows []readingWindow,
	agents string, covers func(model string) bool,
) error {
	// Cut each window at the readings that need an amount.
	type cut struct{ slot, window int }
	var ranges []db.UsageRange
	var cuts []cut
	slot := 0
	for i, w := range windows {
		last := h.Windows[i].ReadAt
		from := w.start
		add := func(to time.Time, at int) {
			// Readings from before the window's start are idle ones of 0%.
			if w.start.IsZero() || to.Before(from) {
				return
			}
			ranges = append(ranges, db.UsageRange{Start: from, End: to})
			cuts = append(cuts, cut{slot: at, window: i})
			from = to
		}
		for ; slot < len(h.Slots); slot++ {
			read := h.Slots[slot].ReadAt
			if read.After(last) {
				break
			}
			if !read.IsZero() {
				add(read, slot)
			}
		}
		add(last, -1)
	}
	entries, err := s.store.GetUsageForRanges(ctx, db.UsageFilter{Agent: agents}, ranges)
	if err != nil {
		return err
	}
	var sum Amount
	for i, entry := range entries {
		if i == 0 || cuts[i].window != cuts[i-1].window {
			sum = Amount{}
		}
		for _, m := range entry.ModelBreakdowns {
			if !covers(m.ModelName) {
				continue
			}
			sum.Tokens += m.InputTokens + m.OutputTokens + m.CacheCreationTokens + m.CacheReadTokens
			if sum.Cost, err = money.Add(sum.Cost, m.Cost); err != nil {
				return err
			}
		}
		amount := sum
		if cuts[i].slot >= 0 {
			h.Slots[cuts[i].slot].Usage = &amount
		} else {
			h.Windows[cuts[i].window].Usage = &amount
		}
	}
	return nil
}

// providerAgents lists, per provider, the agents whose sessions draw on its
// plan limits, as an agent filter value.
var providerAgents = map[string]string{
	"claude":      "claude,cowork,claude-ai",
	"codex":       "codex",
	"antigravity": "antigravity,antigravity-cli",
	"gemini":      "gemini",
}

var (
	camelBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	keySeparator  = regexp.MustCompile(`[\s_.-]+`)
)

// resourceModels tells which models count toward a resource, from its key:
// every model for "session" and "weekly", one family for keys such as
// "opusWeekly" or "gemini_5h", and all but Gemini for "nonGeminiWeekly". It
// reports false for a key it does not know.
func resourceModels(key string) (func(model string) bool, bool) {
	spaced := strings.ToLower(camelBoundary.ReplaceAllString(key, "$1 $2"))
	var family []string
	for _, word := range keySeparator.Split(spaced, -1) {
		switch word {
		case "", "session", "weekly", "5h", "7d":
		default:
			family = append(family, word)
		}
	}
	has := func(name string) func(string) bool {
		return func(model string) bool { return strings.Contains(strings.ToLower(model), name) }
	}
	switch name := strings.Join(family, " "); name {
	case "":
		return func(string) bool { return true }, true
	case "opus", "sonnet", "haiku", "fable", "gemini":
		return has(name), true
	case "non gemini":
		gemini := has("gemini")
		return func(model string) bool { return !gemini(model) }, true
	}
	return nil, false
}
