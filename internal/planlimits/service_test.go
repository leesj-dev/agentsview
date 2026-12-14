package planlimits

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
)

func script(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake limits commands are shell scripts")
	}
	path, err := filepath.Abs(filepath.Join("testdata", name))
	require.NoError(t, err)
	return path
}

func newTestService(
	t *testing.T, cfg config.LimitsConfig,
) (*Service, *db.DB) {
	t.Helper()
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "archive.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	if cfg.Interval == 0 {
		cfg.Interval = time.Minute
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	svc := New(t.Context(), cfg, d)
	svc.now = func() time.Time { return time.Date(2026, 12, 11, 1, 41, 0, 0, time.UTC) }
	return svc, d
}

func TestParseEnvelopeBothSchemas(t *testing.T) {
	for _, name := range []string{"envelope_openusage.json", "envelope_crossbar.json"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", name))
			require.NoError(t, err)
			observed := time.Date(2026, 12, 11, 1, 41, 0, 0, time.UTC)
			p, err := parseEnvelope(data, observed)
			require.NoError(t, err)
			assert.True(t, supportedSchema(p.schema))

			accounts := p.reading.Accounts
			require.Len(t, accounts, 3)
			byID := map[string]db.PlanLimitAccount{}
			for _, a := range accounts {
				byID[a.AccountID] = a
			}
			// Two accounts of one provider stay separate.
			assert.Equal(t, "codex", byID["codex@1a2b3c4d"].ProviderKind)
			assert.Equal(t, "codex", byID["codex@5e6f7a8b"].ProviderKind)
			// A key without "@" is its own kind.
			assert.Equal(t, "claude", byID["claude"].ProviderKind)
			// Missing fields stay missing.
			assert.Empty(t, byID["codex@5e6f7a8b"].Plan)
			assert.True(t, byID["claude"].ExpiresAt.IsZero())
			assert.JSONEq(t, `{}`, string(byID["claude"].Resources))
			// Resources pass through, including keys nothing knows about.
			assert.Contains(t, string(byID["codex@1a2b3c4d"].Resources), `"futureField":{"nested":true}`)

			// Only consumption resources with a used amount are sampled.
			var keys []string
			for _, s := range p.reading.Samples {
				keys = append(keys, s.AccountID+"/"+s.ResourceKey)
			}
			assert.ElementsMatch(t,
				[]string{"codex@1a2b3c4d/session", "codex@1a2b3c4d/weekly", "codex@5e6f7a8b/session"}, keys)
		})
	}
}

func TestParseEnvelopeRejectsUnknownSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "envelope_unknown.json"))
	require.NoError(t, err)
	p, err := parseEnvelope(data, time.Now())
	require.ErrorIs(t, err, ErrUnknownSchema)
	assert.Equal(t, "openusage.limits.v3", p.schema)
	assert.Empty(t, p.reading.Accounts)
}

func TestRunStoresAccountsForBothSchemas(t *testing.T) {
	for _, name := range []string{"print_openusage.sh", "print_crossbar.sh"} {
		t.Run(name, func(t *testing.T) {
			svc, d := newTestService(t, config.LimitsConfig{Command: script(t, name)})
			require.NoError(t, svc.RunScheduled(t.Context()))

			accounts, err := d.ListPlanLimitAccounts(t.Context())
			require.NoError(t, err)
			assert.Len(t, accounts, 3)
			snap, err := svc.Snapshot(t.Context(), time.UTC)
			require.NoError(t, err)
			assert.Equal(t, OutcomeOK, snap.Source.Outcome)
			assert.True(t, snap.Source.Enabled)
			assert.NotEmpty(t, snap.Source.Schema)
			assert.False(t, snap.Source.LastRunAt.IsZero())
		})
	}
}

func TestRunOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		script      string
		timeout     time.Duration
		wantOutcome string
		wantErr     bool
		wantStored  int
		wantMessage string
	}{
		{name: "unknown schema", script: "print_unknown.sh", wantOutcome: OutcomeUnknownSchema, wantMessage: "openusage.limits.v3"},
		{name: "garbage output", script: "print_garbage.sh", wantOutcome: OutcomeFailed, wantErr: true},
		{name: "exit 2 is a configuration error", script: "exit2.sh", wantOutcome: OutcomeConfigError, wantMessage: "unknown provider"},
		{name: "exit 4 is no data, not a failure", script: "exit4.sh", wantOutcome: OutcomeNoData},
		{name: "other exit codes fail with backoff", script: "exit1.sh", wantOutcome: OutcomeFailed, wantErr: true, wantMessage: "boom"},
		{name: "timeout", script: "hang.sh", timeout: 300 * time.Millisecond, wantOutcome: OutcomeFailed, wantErr: true, wantMessage: "timed out"}, //nolint:kennlint // deadlinetest: the command timeout expiring is the asserted result; hang.sh sleeps past it
		{name: "output over 1 MiB", script: "big.sh", wantOutcome: OutcomeFailed, wantErr: true, wantMessage: "more than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, d := newTestService(t, config.LimitsConfig{
				Command: script(t, tt.script), Timeout: tt.timeout,
			})
			err := svc.RunScheduled(t.Context())
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			snap, serr := svc.Snapshot(t.Context(), time.UTC)
			require.NoError(t, serr)
			assert.Equal(t, tt.wantOutcome, snap.Source.Outcome)
			assert.Contains(t, snap.Source.Message, tt.wantMessage)
			accounts, lerr := d.ListPlanLimitAccounts(t.Context())
			require.NoError(t, lerr)
			assert.Empty(t, accounts, "nothing is stored on this path")
		})
	}
}

func TestMissingCommandFails(t *testing.T) {
	svc, _ := newTestService(t, config.LimitsConfig{Command: "/nonexistent/limits-cli"})
	require.Error(t, svc.RunScheduled(t.Context()))
	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Equal(t, OutcomeFailed, snap.Source.Outcome)
}

func TestConfigErrorStopsScheduledRuns(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIMITS_TEST_DIR", dir)
	svc, _ := newTestService(t, config.LimitsConfig{Command: script(t, "exit2.sh")})
	require.NoError(t, svc.RunScheduled(t.Context()))
	first, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	svc.now = func() time.Time { return time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC) }
	require.NoError(t, svc.RunScheduled(t.Context()))
	second, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Equal(t, first.Source.LastRunAt, second.Source.LastRunAt, "a latched configuration error is not retried")
	assert.Equal(t, OutcomeConfigError, second.Source.Outcome)
}

func TestNoDataKeepsPreviousReadings(t *testing.T) {
	svc, d := newTestService(t, config.LimitsConfig{Command: script(t, "print_openusage.sh")})
	require.NoError(t, svc.RunScheduled(t.Context()))
	svc.cfg.Command = script(t, "exit4.sh")
	require.NoError(t, svc.RunScheduled(t.Context()))
	accounts, err := d.ListPlanLimitAccounts(t.Context())
	require.NoError(t, err)
	assert.Len(t, accounts, 3)
}

func TestDisabledServiceReportsOff(t *testing.T) {
	svc, _ := newTestService(t, config.LimitsConfig{})
	assert.False(t, svc.Enabled())
	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.False(t, snap.Source.Enabled)
	assert.Equal(t, OutcomeOff, snap.Source.Outcome)
	assert.Empty(t, snap.Accounts)
	require.NoError(t, svc.Refresh(t.Context()))

	var nilSvc *Service
	snap, err = nilSvc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Equal(t, OutcomeOff, snap.Source.Outcome)
}

func TestSnapshotRecomputesStaleAtReadTime(t *testing.T) {
	svc, _ := newTestService(t, config.LimitsConfig{Command: script(t, "print_openusage.sh")})
	require.NoError(t, svc.RunScheduled(t.Context()))

	byID := func() map[string]Account {
		snap, err := svc.Snapshot(t.Context(), time.UTC)
		require.NoError(t, err)
		out := map[string]Account{}
		for _, a := range snap.Accounts {
			out[a.AccountID] = a
		}
		return out
	}
	svc.now = func() time.Time { return time.Date(2026, 12, 11, 1, 45, 0, 0, time.UTC) }
	fresh := byID()
	assert.False(t, fresh["codex@1a2b3c4d"].Stale)

	svc.now = func() time.Time { return time.Date(2026, 12, 11, 1, 50, 0, 0, time.UTC) }
	aged := byID()
	assert.True(t, aged["codex@1a2b3c4d"].Stale)
	assert.False(t, aged["claude"].Stale, "no expiry reported, so nothing to compare")
}

func TestSnapshotResourcesPassThroughWithTodayDelta(t *testing.T) {
	svc, d := newTestService(t, config.LimitsConfig{Command: script(t, "print_openusage.sh")})
	require.NoError(t, svc.RunScheduled(t.Context()))
	used := func(v float64) *float64 { return &v }
	// An earlier reading today lets the weekly resource report a delta.
	require.NoError(t, d.StorePlanLimitReading(t.Context(), db.PlanLimitReading{Samples: []db.PlanLimitSample{{
		AccountID: "codex@1a2b3c4d", ResourceKey: "weekly",
		FetchedAt: time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC),
		Used:      used(24), Limit: used(100), WindowSeconds: 604800,
		ResetsAt: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
	}}, ObservedAt: time.Now()}))

	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	var account Account
	for _, a := range snap.Accounts {
		if a.AccountID == "codex@1a2b3c4d" {
			account = a
		}
	}
	require.NotNil(t, account.Resources)
	assert.Equal(t, "6", string(account.Resources["weekly"]["today_delta"]))
	assert.NotContains(t, account.Resources["session"], "today_delta", "5-hour windows get no delta")
	assert.NotContains(t, account.Resources["credits"], "today_delta")
	assert.Equal(t, "821", string(account.Resources["credits"]["available"]))
	assert.Equal(t, `{"nested":true}`, string(account.Resources["credits"]["futureField"]))
}

func TestRefreshIsSingleFlight(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIMITS_TEST_DIR", dir)
	svc, _ := newTestService(t, config.LimitsConfig{Command: script(t, "count_and_print.sh")})

	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Go(func() { errs[i] = svc.Refresh(t.Context()) })
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	runs, err := os.ReadFile(filepath.Join(dir, "limits_runs"))
	require.NoError(t, err)
	assert.LessOrEqual(t, strings.Count(string(runs), "run"), 2,
		"callers that arrive during a run join it instead of starting their own")
	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Len(t, snap.Accounts, 3)
	assert.False(t, snap.Source.Refreshing)
}

func TestRefreshCommandGuard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIMITS_TEST_DIR", dir)
	svc, _ := newTestService(t, config.LimitsConfig{
		Command:        script(t, "print_openusage.sh"),
		RefreshCommand: []string{script(t, "refresh_ok.sh")},
	})
	now := time.Date(2026, 12, 11, 1, 41, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	count := func() int {
		data, err := os.ReadFile(filepath.Join(dir, "refresh_runs"))
		if os.IsNotExist(err) {
			return 0
		}
		require.NoError(t, err)
		return strings.Count(string(data), "refresh")
	}

	require.NoError(t, svc.Refresh(t.Context()))
	assert.Equal(t, 1, count())
	now = now.Add(20 * time.Second)
	require.NoError(t, svc.Refresh(t.Context()))
	assert.Equal(t, 1, count(), "a refresh within 30 s reuses the last refresh command run")
	now = now.Add(11 * time.Second)
	require.NoError(t, svc.Refresh(t.Context()))
	assert.Equal(t, 2, count())

	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Equal(t, OutcomeOK, snap.Source.Outcome, "the limits command still ran each time")
	assert.Empty(t, snap.Source.RefreshError)
}

func TestRefreshCommandFailureIsReportedNotFatal(t *testing.T) {
	t.Setenv("LIMITS_TEST_DIR", t.TempDir())
	svc, _ := newTestService(t, config.LimitsConfig{
		Command:        script(t, "print_openusage.sh"),
		RefreshCommand: []string{script(t, "refresh_fail.sh")},
	})
	require.NoError(t, svc.Refresh(t.Context()))
	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	assert.Contains(t, snap.Source.RefreshError, "login expired")
	assert.Equal(t, OutcomeOK, snap.Source.Outcome)
	assert.Len(t, snap.Accounts, 3)
}
