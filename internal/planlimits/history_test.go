package planlimits

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/money"
)

const week = 604800

func reading(account, resource, at string, used float64, resetsAt string, window int64) db.PlanLimitSample {
	return db.PlanLimitSample{
		AccountID: account, ResourceKey: resource, FetchedAt: utc(at),
		Used: &used, ResetsAt: utc(resetsAt), WindowSeconds: window,
	}
}

// utc parses "2026-12-20 09:00"; an empty string is the zero time.
func utc(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func percents(h History) map[string]float64 {
	out := map[string]float64{}
	for _, s := range h.Slots {
		if s.Percent != nil {
			out[s.Start.Format("01-02 15:04")] = *s.Percent
		}
	}
	return out
}

func TestBuildHistoryWeeklyKeepsTheLastReadingOfEachHalfDay(t *testing.T) {
	seoul, err := time.LoadLocation("Asia/Seoul")
	require.NoError(t, err)
	h, _ := buildHistory([]db.PlanLimitSample{
		reading("codex@a", "weekly", "2026-12-20 16:00", 10, "2026-12-25 00:00", week), // 01:00 on the 21st
		reading("codex@a", "weekly", "2026-12-21 02:59", 14, "2026-12-25 00:00", week), // 11:59
		reading("codex@a", "weekly", "2026-12-21 03:00", 15, "2026-12-25 00:00", week), // 12:00
	}, utc("2026-12-22 01:00"), seoul) // 10:00 on the 22nd

	assert.Equal(t, map[string]float64{"12-21 00:00": 14, "12-21 12:00": 15}, percents(h))
	// 27 full days and the first half of today; the afternoon is not drawn.
	require.Len(t, h.Slots, 55)
	assert.Equal(t, "11-25 00:00", h.Slots[0].Start.Format("01-02 15:04"))
	assert.Nil(t, h.Slots[54].Percent, "nothing was fetched today")
}

func TestBuildHistoryShortWindowsUseHours(t *testing.T) {
	h, _ := buildHistory([]db.PlanLimitSample{
		reading("claude", "session", "2026-12-22 08:10", 30, "2026-12-22 09:00", 18000),
		reading("claude", "session", "2026-12-22 09:20", 5, "2026-12-22 14:00", 18000),
	}, utc("2026-12-22 09:30"), time.UTC)

	require.Len(t, h.Slots, 48)
	assert.Equal(t, map[string]float64{"12-22 08:00": 30, "12-22 09:00": 5}, percents(h))
	require.Len(t, h.Windows, 2)
	assert.Equal(t, utc("2026-12-22 04:00"), h.Windows[0].Start)
	assert.InDelta(t, 30, h.Windows[0].Percent, 0)
	assert.False(t, h.Windows[0].Current)
	assert.Equal(t, utc("2026-12-22 09:00"), h.Windows[1].Start)
	assert.True(t, h.Windows[1].Current)
}

func TestBuildHistoryWindows(t *testing.T) {
	type window struct {
		start   string
		percent float64
	}
	tests := []struct {
		name    string
		samples []db.PlanLimitSample
		want    []window
	}{
		{
			name: "a reset time sliding while idle opens one window",
			samples: []db.PlanLimitSample{
				reading("a", "session", "2026-12-22 05:00", 0, "2026-12-22 10:00", 18000),
				reading("a", "session", "2026-12-22 06:00", 0, "2026-12-22 11:00", 18000),
				reading("a", "session", "2026-12-22 07:00", 3, "2026-12-22 11:30", 18000),
			},
			want: []window{{"2026-12-22 06:30", 3}},
		},
		{
			name: "a reset ahead of schedule starts the next window early",
			samples: []db.PlanLimitSample{
				reading("a", "session", "2026-12-22 05:00", 90, "2026-12-22 08:00", 18000),
				reading("a", "session", "2026-12-22 06:10", 2, "2026-12-22 11:00", 18000),
			},
			want: []window{{"2026-12-22 03:00", 90}, {"2026-12-22 06:00", 2}},
		},
		{
			name: "a window never starts before the previous window's last reading",
			samples: []db.PlanLimitSample{
				reading("a", "session", "2026-12-22 05:00", 90, "2026-12-22 05:01", 18000),
				reading("a", "session", "2026-12-22 05:10", 2, "2026-12-22 09:58", 18000),
			},
			want: []window{{"2026-12-22 00:01", 90}, {"2026-12-22 05:00", 2}},
		},
		{
			name: "without a reset time the start is unknown",
			samples: []db.PlanLimitSample{
				reading("a", "session", "2026-12-22 05:00", 60, "", 18000),
				reading("a", "session", "2026-12-22 06:00", 4, "", 18000),
			},
			want: []window{{"", 60}, {"", 4}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, _ := buildHistory(tt.samples, utc("2026-12-22 08:00"), time.UTC)
			var got []window
			for _, w := range h.Windows {
				start := ""
				if !w.Start.IsZero() {
					start = w.Start.Format("2006-01-02 15:04")
				}
				got = append(got, window{start, w.Percent})
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestResourceModels(t *testing.T) {
	tests := []struct {
		key, model string
		want       bool
	}{
		{"weekly", "claude-opus-4-5", true},
		{"session", "gemini-3-pro", true},
		{"opusWeekly", "claude-opus-4-5", true},
		{"opusWeekly", "claude-sonnet-4-5", false},
		{"gemini_5h", "Gemini 3 Pro", true},
		{"geminiWeekly", "claude-sonnet-4-5", false},
		{"nonGeminiWeekly", "claude-sonnet-4-5", true},
		{"nonGeminiWeekly", "gemini-3-pro", false},
	}
	for _, tt := range tests {
		covers, ok := resourceModels(tt.key)
		require.True(t, ok, tt.key)
		assert.Equal(t, tt.want, covers(tt.model), "%s covers %s", tt.key, tt.model)
	}
	_, ok := resourceModels("extraUsage")
	assert.False(t, ok, "an unknown key must not count every model")
}

func seedHistory(t *testing.T, d *db.DB, accounts []string, samples ...db.PlanLimitSample) {
	t.Helper()
	r := db.PlanLimitReading{Samples: samples, ObservedAt: utc("2026-12-22 09:00")}
	for _, id := range accounts {
		r.Accounts = append(r.Accounts, db.PlanLimitAccount{
			AccountID: id, ProviderKind: "antigravity", DisplayName: id,
			FetchedAt: utc("2026-12-22 09:00"), Resources: jsontext.Value(`{}`), SourceSchema: "crossbar.limits.v2",
		})
	}
	require.NoError(t, d.StorePlanLimitReading(t.Context(), r))
}

func TestHistoryAddsUsageUpToEachReading(t *testing.T) {
	svc, d := newTestService(t, config.LimitsConfig{Command: script(t, "print_openusage.sh")})
	svc.now = func() time.Time { return utc("2026-12-22 09:30") }
	seedHistory(
		t, d, []string{"antigravity@a"},
		reading("antigravity@a", "geminiWeekly", "2026-12-20 20:00", 40, "2026-12-21 06:00", week),
		reading("antigravity@a", "geminiWeekly", "2026-12-21 10:00", 5, "2026-12-28 06:00", week),
		reading("antigravity@a", "geminiWeekly", "2026-12-22 09:00", 20, "2026-12-28 06:00", week),
	)
	require.NoError(t, d.UpsertModelPricing([]db.ModelPricing{
		{ModelPattern: "gemini-test", InputPerMTok: money.MustParseDollars("10")},
		{ModelPattern: "claude-test", InputPerMTok: money.MustParseDollars("10")},
	}))
	dbtest.SeedSession(t, d, "ide", "proj", func(s *db.Session) { s.Agent = "antigravity" })
	dbtest.SeedSession(t, d, "cli", "proj", func(s *db.Session) { s.Agent = "antigravity-cli" })
	dbtest.SeedSession(t, d, "other", "proj", func(s *db.Session) { s.Agent = "gemini" })
	say := func(session string, ordinal int, at, model, input string) db.Message {
		return db.Message{
			SessionID: session, Ordinal: ordinal, Role: "assistant", Content: "reply",
			Timestamp: utc(at).Format(time.RFC3339), Model: model,
			TokenUsage: jsontext.Value(`{"input_tokens":` + input + `}`),
		}
	}
	dbtest.SeedMessages(
		t, d,
		say("ide", 0, "2026-12-14 07:00", "gemini-test", "1000000"), // first window
		say("ide", 1, "2026-12-21 01:00", "gemini-test", "7"),       // after its last reading
		say("ide", 2, "2026-12-21 08:00", "gemini-test", "200000"),  // second window
		say("ide", 3, "2026-12-21 09:00", "claude-test", "900000"),  // another limit's model
		say("ide", 4, "2026-12-22 09:10", "gemini-test", "3"),       // after the last reading
	)
	dbtest.SeedMessages(t, d, say("cli", 0, "2026-12-21 11:00", "gemini-test", "300000"))
	dbtest.SeedMessages(t, d, say("other", 0, "2026-12-21 11:00", "gemini-test", "500000"))

	h, err := svc.History(t.Context(), "antigravity@a", "geminiWeekly", time.UTC, true)
	require.NoError(t, err)
	assert.Equal(t, UsageIncluded, h.Usage)
	require.Len(t, h.Windows, 2)
	require.NotNil(t, h.Windows[0].Usage)
	require.NotNil(t, h.Windows[1].Usage)
	assert.Equal(t, Amount{Tokens: 1000000, Cost: money.MustParseDollars("10")}, *h.Windows[0].Usage)
	assert.Equal(t, Amount{Tokens: 500000, Cost: money.MustParseDollars("5")}, *h.Windows[1].Usage)
	slots := map[string]int{}
	for _, s := range h.Slots {
		if s.Usage != nil {
			slots[s.Start.Format("01-02 15:04")] = s.Usage.Tokens
		}
	}
	assert.Equal(t, map[string]int{
		"12-20 12:00": 1000000, "12-21 00:00": 200000, "12-22 00:00": 500000,
	}, slots)

	h, err = svc.History(t.Context(), "antigravity@a", "geminiWeekly", time.UTC, false)
	require.NoError(t, err)
	assert.Equal(t, UsageAvailable, h.Usage)
	assert.Nil(t, h.Windows[1].Usage)
}

func TestHistoryLeavesUsageOutWhenItCannotBeAttributed(t *testing.T) {
	svc, d := newTestService(t, config.LimitsConfig{Command: script(t, "print_openusage.sh")})
	svc.now = func() time.Time { return utc("2026-12-22 09:30") }
	const resets = "2026-12-28 06:00"
	seedHistory(
		t, d, []string{"antigravity@a", "antigravity@b"},
		reading("antigravity@a", "weekly", "2026-12-22 09:00", 20, resets, week),
		reading("antigravity@a", "extraUsage", "2026-12-22 09:00", 20, resets, week),
		// Last seen before the range the history covers.
		reading("antigravity@b", "weekly", "2026-11-20 09:00", 20, "2026-11-22 09:00", week),
	)
	status := func(resource string) string {
		h, err := svc.History(t.Context(), "antigravity@a", resource, time.UTC, true)
		require.NoError(t, err)
		return h.Usage
	}
	assert.Equal(t, UsageIncluded, status("weekly"), "an account not seen in the range does not count")
	assert.Equal(t, UsageUnsupported, status("extraUsage"))

	seedHistory(t, d, nil, reading("antigravity@b", "weekly", "2026-12-22 08:00", 3, resets, week))
	assert.Equal(t, UsageMultipleAccounts, status("weekly"))
}
