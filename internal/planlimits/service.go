package planlimits

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"strconv"
	"sync"
	"time"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
)

// Outcomes of the last run, as reported in Source.Outcome.
const (
	OutcomeOff           = "off"
	OutcomeOK            = "ok"
	OutcomeNoData        = "no_data"
	OutcomeConfigError   = "config_error"
	OutcomeFailed        = "failed"
	OutcomeUnknownSchema = "unknown_schema"
)

const (
	// exitConfigError and exitNoData are the exit codes both CLIs share.
	exitConfigError = 2
	exitNoData      = 4
	// RefreshCommandInterval is the shortest time between two runs of the
	// optional refresh command, however often refresh is requested.
	RefreshCommandInterval = 30 * time.Second
	// RefreshCommandTimeout bounds one run of the refresh command.
	RefreshCommandTimeout = 60 * time.Second
)

// Store is the archive surface the service needs. *db.DB implements it.
type Store interface {
	StorePlanLimitReading(ctx context.Context, reading db.PlanLimitReading) error
	PrunePlanLimitSamples(ctx context.Context, before time.Time) (int64, error)
	ListPlanLimitAccounts(ctx context.Context) ([]db.PlanLimitAccount, error)
	ListPlanLimitSamplesForDay(
		ctx context.Context, dayStart time.Time, minWindowSeconds int64,
	) ([]db.PlanLimitSample, error)
	ListPlanLimitSamples(
		ctx context.Context, accountID, resourceKey string,
	) ([]db.PlanLimitSample, error)
	CountSampledPlanLimitAccounts(
		ctx context.Context, providerKind string, since time.Time,
	) (int, error)
	GetUsageForRanges(
		ctx context.Context, f db.UsageFilter, ranges []db.UsageRange,
	) ([]db.UsageSeriesHourlyEntry, error)
}

// Source is the state of the limits command: whether it is configured and
// what its last run did.
type Source struct {
	Enabled   bool
	LastRunAt time.Time
	Outcome   string
	Message   string
	// Schema is the last schema the command printed, accepted or not.
	Schema     string
	Refreshing bool
	// RefreshError is the last failure of the refresh command, kept apart
	// from Message because a refresh failure never fails the refresh.
	RefreshError string
}

// Account is one account as served to clients.
type Account struct {
	AccountID    string
	ProviderKind string
	DisplayName  string
	Plan         string
	FetchedAt    time.Time
	ExpiresAt    time.Time
	Stale        bool
	ObservedAt   time.Time
	// SignIn is set when the switch command reported this account.
	SignIn *SignIn
	// Resources maps each resource key to its members as received, plus
	// "today_delta" where one could be computed.
	Resources map[string]map[string]jsontext.Value
}

// Snapshot is the state served by the limits API.
type Snapshot struct {
	Source   Source
	Accounts []Account
}

// Service runs the limits command and serves what it stored.
type Service struct {
	lifetime context.Context
	cfg      config.LimitsConfig
	store    Store
	now      func() time.Time

	// runMu serializes runs of the limits command, scheduled or manual.
	runMu sync.Mutex
	// switchMu serializes runs of the switch command.
	switchMu sync.Mutex

	mu              sync.Mutex
	source          Source
	configLatched   bool
	lastRefreshRun  time.Time
	refreshInFlight *refreshFlight
	// signIns is the switch command's last report, by account id. It lives
	// in memory only: it describes the machine now, not a reading to keep.
	signIns map[string]SignIn
}

type refreshFlight struct {
	done chan struct{}
	err  error
}

// New returns a service for cfg. ctx is the daemon's lifetime: a refresh
// shared by several requests runs under it, so one caller going away does not
// cancel the others.
func New(ctx context.Context, cfg config.LimitsConfig, store Store) *Service {
	s := &Service{lifetime: ctx, cfg: cfg, store: store, now: time.Now}
	s.source = Source{Enabled: cfg.Enabled(), Outcome: OutcomeOff}
	if cfg.Enabled() {
		s.source.Outcome = OutcomeNoData
		s.source.Message = "waiting for the first run of the limits command"
	}
	return s
}

// Enabled reports whether a limits command is configured.
func (s *Service) Enabled() bool { return s != nil && s.cfg.Enabled() }

// Interval is the configured time between scheduled runs.
func (s *Service) Interval() time.Duration { return s.cfg.Interval }

// RunScheduled runs the limits command once for the poller. A command that
// reported a configuration error stays stopped until the daemon restarts.
func (s *Service) RunScheduled(ctx context.Context) error {
	s.mu.Lock()
	latched := s.configLatched
	s.mu.Unlock()
	if latched {
		return nil
	}
	err := s.runOnce(ctx)
	s.readSignIns(ctx)
	return err
}

// runOnce runs the limits command, stores the result and updates the source
// status. The returned error asks the poller for a backoff retry.
func (s *Service) runOnce(ctx context.Context) error {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	res := runCommand(ctx, []string{s.cfg.Command}, s.cfg.Timeout, MaxOutputBytes)
	if ctx.Err() != nil && res.startErr != nil {
		return ctx.Err()
	}
	observed := s.now().UTC()
	outcome, message, schema, err := s.interpret(ctx, res, observed)

	s.mu.Lock()
	s.source.LastRunAt = observed
	s.source.Outcome = outcome
	s.source.Message = message
	if schema != "" {
		s.source.Schema = schema
	}
	if outcome == OutcomeConfigError {
		s.configLatched = true
	}
	s.mu.Unlock()
	return err
}

// interpret turns one run into an outcome, storing what it can.
func (s *Service) interpret(
	ctx context.Context, res result, observed time.Time,
) (outcome, message, schema string, err error) {
	switch {
	case res.startErr != nil:
		msg := withDetail("cannot run the limits command", res.startErr.Error())
		return OutcomeFailed, msg, "", errors.New(msg)
	case res.timedOut:
		msg := fmt.Sprintf("the limits command timed out after %s", s.cfg.Timeout)
		return OutcomeFailed, msg, "", errors.New(msg)
	case res.overflow:
		msg := fmt.Sprintf("the limits command printed more than %d bytes", MaxOutputBytes)
		return OutcomeFailed, msg, "", errors.New(msg)
	case res.exitCode == exitConfigError:
		return OutcomeConfigError,
			withDetail("the limits command reported a configuration error (exit 2)", res.stderr),
			"", nil
	case res.exitCode == exitNoData:
		// The empty envelope still prints; keep whatever it holds.
		if p, perr := parseEnvelope(res.stdout, observed); perr == nil {
			if serr := s.store.StorePlanLimitReading(ctx, p.reading); serr != nil {
				msg := withDetail("cannot store the limits reading", serr.Error())
				return OutcomeFailed, msg, p.schema, serr
			}
			return OutcomeNoData, "the limits source has no data yet", p.schema, nil
		}
		return OutcomeNoData, "the limits source has no data yet", "", nil
	case res.exitCode != 0:
		msg := withDetail(fmt.Sprintf("the limits command exited with status %d", res.exitCode), res.stderr)
		return OutcomeFailed, msg, "", errors.New(msg)
	}

	p, perr := parseEnvelope(res.stdout, observed)
	if errors.Is(perr, ErrUnknownSchema) {
		return OutcomeUnknownSchema, withDetail("not stored", perr.Error()), p.schema, nil
	}
	if perr != nil {
		msg := withDetail("cannot read the limits output", perr.Error())
		return OutcomeFailed, msg, "", errors.New(msg)
	}
	if serr := s.store.StorePlanLimitReading(ctx, p.reading); serr != nil {
		msg := withDetail("cannot store the limits reading", serr.Error())
		if errors.Is(serr, db.ErrWriterClosed) {
			// Maintenance holds the writer; the next run retries.
			return OutcomeFailed, msg, p.schema, nil
		}
		return OutcomeFailed, msg, p.schema, serr
	}
	if _, perr := s.store.PrunePlanLimitSamples(ctx, observed.Add(-db.PlanLimitSampleRetention)); perr != nil {
		log.Printf("limits: pruning samples: %v", perr)
	}
	return OutcomeOK, "", p.schema, nil
}

// Refresh runs the optional refresh command, then the limits command, and
// stores the result. Concurrent calls share one run. A refresh command that
// ran less than RefreshCommandInterval ago is not run again, and its failure
// is reported in Source.RefreshError without failing the call.
func (s *Service) Refresh(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	s.mu.Lock()
	if flight := s.refreshInFlight; flight != nil {
		s.mu.Unlock()
		return waitFlight(ctx, flight)
	}
	flight := &refreshFlight{done: make(chan struct{})}
	s.refreshInFlight = flight
	s.mu.Unlock()

	// The run is shared by every caller that joins it, so it belongs to the
	// daemon rather than to the first request. The refresh and limits
	// commands carry their own timeouts, which bound it.
	go func() {
		flight.err = s.refreshOnce(s.lifetime)
		s.mu.Lock()
		s.refreshInFlight = nil
		s.mu.Unlock()
		close(flight.done)
	}()
	return waitFlight(ctx, flight)
}

func waitFlight(ctx context.Context, flight *refreshFlight) error {
	select {
	case <-flight.done:
		return flight.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) refreshOnce(ctx context.Context) error {
	if len(s.cfg.RefreshCommand) > 0 {
		s.mu.Lock()
		due := s.now().Sub(s.lastRefreshRun) >= RefreshCommandInterval
		if due {
			s.lastRefreshRun = s.now()
		}
		s.mu.Unlock()
		if due {
			res := runCommand(ctx, s.cfg.RefreshCommand, RefreshCommandTimeout, MaxOutputBytes)
			refreshErr := refreshFailure(res)
			s.mu.Lock()
			s.source.RefreshError = refreshErr
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	latched := s.configLatched
	s.mu.Unlock()
	if latched {
		return nil
	}
	err := s.runOnce(ctx)
	s.readSignIns(ctx)
	return err
}

func refreshFailure(res result) string {
	switch {
	case res.startErr != nil:
		return withDetail("cannot run the refresh command", res.startErr.Error())
	case res.timedOut:
		return fmt.Sprintf("the refresh command timed out after %s", RefreshCommandTimeout)
	case res.overflow:
		return "the refresh command printed too much output"
	case res.exitCode != 0:
		return withDetail(fmt.Sprintf("the refresh command exited with status %d", res.exitCode), res.stderr)
	}
	return ""
}

// Snapshot returns the source status and every stored account. today is
// computed in loc, so each weekly resource carries the points it used since
// local midnight.
func (s *Service) Snapshot(ctx context.Context, loc *time.Location) (Snapshot, error) {
	snap := Snapshot{Accounts: []Account{}}
	if s == nil {
		snap.Source = Source{Outcome: OutcomeOff}
		return snap, nil
	}
	s.mu.Lock()
	snap.Source = s.source
	snap.Source.Refreshing = s.refreshInFlight != nil
	signIns := s.signIns
	s.mu.Unlock()
	if !s.Enabled() {
		return snap, nil
	}

	accounts, err := s.store.ListPlanLimitAccounts(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	now := s.now()
	dayStart := DayStart(now, loc)
	samples, err := s.store.ListPlanLimitSamplesForDay(ctx, dayStart, WeeklyWindowSeconds)
	if err != nil {
		return Snapshot{}, err
	}
	deltas := todayDeltas(samples, dayStart)

	for _, a := range accounts {
		out := Account{
			AccountID: a.AccountID, ProviderKind: a.ProviderKind,
			DisplayName: a.DisplayName, Plan: a.Plan, FetchedAt: a.FetchedAt,
			ExpiresAt: a.ExpiresAt, ObservedAt: a.ObservedAt,
			Stale: !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt),
		}
		if signIn, ok := signIns[a.AccountID]; ok {
			out.SignIn = &signIn
		}
		var resources map[string]map[string]jsontext.Value
		if err := json.Unmarshal(a.Resources, &resources); err != nil || resources == nil {
			resources = map[string]map[string]jsontext.Value{}
		}
		for key, members := range resources {
			if members == nil {
				members = map[string]jsontext.Value{}
				resources[key] = members
			}
			if delta, ok := deltas[sampleKey{a.AccountID, key}]; ok {
				members["today_delta"] = jsontext.Value(strconv.Itoa(delta))
			}
		}
		out.Resources = resources
		snap.Accounts = append(snap.Accounts, out)
	}
	return snap, nil
}

type sampleKey struct{ account, resource string }

// todayDeltas groups samples (ordered by account, resource and time) and
// computes each group's delta.
func todayDeltas(samples []db.PlanLimitSample, dayStart time.Time) map[sampleKey]int {
	out := map[sampleKey]int{}
	for i := 0; i < len(samples); {
		j := i
		for j < len(samples) &&
			samples[j].AccountID == samples[i].AccountID &&
			samples[j].ResourceKey == samples[i].ResourceKey {
			j++
		}
		if delta, ok := TodayDelta(samples[i:j], dayStart); ok {
			out[sampleKey{samples[i].AccountID, samples[i].ResourceKey}] = delta
		}
		i = j
	}
	return out
}
