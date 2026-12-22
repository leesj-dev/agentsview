package server_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/planlimits"
	"go.kenn.io/agentsview/internal/server"
)

// deferredStore lets a test build the service before the server opens the
// archive the service writes to.
type deferredStore struct{ planlimits.Store }

func limitsScript(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake limits commands are shell scripts")
	}
	path, err := filepath.Abs(filepath.Join("..", "planlimits", "testdata", name))
	require.NoError(t, err)
	return path
}

func setupLimits(t *testing.T, script string) (*testEnv, *planlimits.Service) {
	t.Helper()
	return setupLimitsConfig(t, config.LimitsConfig{Command: limitsScript(t, script)})
}

func setupLimitsConfig(t *testing.T, cfg config.LimitsConfig) (*testEnv, *planlimits.Service) {
	t.Helper()
	store := &deferredStore{}
	cfg.Interval, cfg.Timeout = time.Minute, 10*time.Second
	svc := planlimits.New(t.Context(), cfg, store)
	te := setupWithServerOpts(t, []server.Option{server.WithPlanLimits(svc)})
	store.Store = te.db
	return te, svc
}

type limitsBody struct {
	Source struct {
		Enabled    bool   `json:"enabled"`
		LastRunAt  string `json:"last_run_at"`
		Outcome    string `json:"outcome"`
		Message    string `json:"message"`
		Schema     string `json:"schema"`
		Refreshing bool   `json:"refreshing"`
	} `json:"source"`
	Accounts []struct {
		AccountID    string                    `json:"account_id"`
		ProviderKind string                    `json:"provider_kind"`
		DisplayName  string                    `json:"display_name"`
		Plan         string                    `json:"plan"`
		FetchedAt    string                    `json:"fetched_at"`
		ExpiresAt    string                    `json:"expires_at"`
		Stale        bool                      `json:"stale"`
		ObservedAt   string                    `json:"observed_at"`
		Resources    map[string]map[string]any `json:"resources"`
		SignIn       *struct {
			Active     bool `json:"active"`
			Switchable bool `json:"switchable"`
		} `json:"sign_in"`
	} `json:"accounts"`
}

func decodeLimits(t *testing.T, code int, body []byte) limitsBody {
	t.Helper()
	require.Equal(t, http.StatusOK, code, "body: %s", body)
	var out limitsBody
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func TestLimitsOffByDefault(t *testing.T) {
	te := setup(t)
	w := te.get(t, "/api/v1/limits")
	got := decodeLimits(t, w.Code, w.Body.Bytes())
	assert.False(t, got.Source.Enabled)
	assert.Equal(t, "off", got.Source.Outcome)
	assert.NotNil(t, got.Accounts)
	assert.Empty(t, got.Accounts)
	assert.Contains(t, w.Body.String(), `"accounts":[]`)

	w = te.post(t, "/api/v1/limits/refresh", "")
	got = decodeLimits(t, w.Code, w.Body.Bytes())
	assert.False(t, got.Source.Enabled)
}

func TestLimitsRefreshStoresAndGetServes(t *testing.T) {
	te, _ := setupLimits(t, "print_crossbar.sh")

	w := te.get(t, "/api/v1/limits")
	before := decodeLimits(t, w.Code, w.Body.Bytes())
	assert.True(t, before.Source.Enabled)
	assert.Empty(t, before.Accounts, "nothing is stored until the first run")

	w = te.post(t, "/api/v1/limits/refresh?timezone=Asia/Seoul", "")
	refreshed := decodeLimits(t, w.Code, w.Body.Bytes())
	assert.True(t, refreshed.Source.Enabled)
	assert.Equal(t, "ok", refreshed.Source.Outcome)
	assert.Equal(t, "crossbar.limits.v2", refreshed.Source.Schema)
	assert.NotEmpty(t, refreshed.Source.LastRunAt)
	require.Len(t, refreshed.Accounts, 3)

	w = te.get(t, "/api/v1/limits?timezone=Asia/Seoul")
	got := decodeLimits(t, w.Code, w.Body.Bytes())
	require.Len(t, got.Accounts, 3)
	byID := map[string]int{}
	for i, a := range got.Accounts {
		byID[a.AccountID] = i
	}
	work := got.Accounts[byID["codex@1a2b3c4d"]]
	assert.Equal(t, "codex", work.ProviderKind)
	assert.Equal(t, "ChatGPT Work", work.DisplayName)
	assert.Equal(t, "Pro 200", work.Plan)
	assert.NotEmpty(t, work.ObservedAt)
	assert.True(t, work.Stale, "the fixture's expiry is long past")
	assert.InDelta(t, 42, work.Resources["session"]["used"], 0.001)
	assert.NotContains(t, work.Resources["session"], "today_delta")
	assert.InDelta(t, 821, work.Resources["credits"]["available"], 0.001)

	claude := got.Accounts[byID["claude"]]
	assert.Empty(t, claude.ExpiresAt)
	assert.False(t, claude.Stale)
	assert.Empty(t, claude.Resources)
}

func TestLimitsRejectsUnknownTimezone(t *testing.T) {
	te, _ := setupLimits(t, "print_openusage.sh")
	assertStatus(t, te.get(t, "/api/v1/limits?timezone=Not/AZone"), http.StatusBadRequest)
}

func TestLimitsReportsFailedCommand(t *testing.T) {
	te, _ := setupLimits(t, "exit1.sh")
	w := te.post(t, "/api/v1/limits/refresh", "")
	got := decodeLimits(t, w.Code, w.Body.Bytes())
	assert.Equal(t, "failed", got.Source.Outcome)
	assert.Contains(t, got.Source.Message, "boom")
}

func TestLimitsMirrorBackedServerReportsOff(t *testing.T) {
	dir := tempDirWithRetryCleanup(t)
	database := dbtest.OpenTestDBAt(t, filepath.Join(dir, "test.db"))
	svc := planlimits.New(t.Context(), config.LimitsConfig{
		Command: limitsScript(t, "print_openusage.sh"), Interval: time.Minute, Timeout: 10 * time.Second,
	}, database)
	cfg := config.Config{Host: "127.0.0.1", DataDir: dir, WriteTimeout: 30 * time.Second}
	// A mirror's store is not the local archive, so the service is ignored.
	srv := server.New(cfg, readOnlyTestStore{Store: database}, nil, server.WithPlanLimits(svc))
	te := &testEnv{srv: srv, handler: wrapTestHandler(cfg, srv.Handler()), db: database, dataDir: dir}

	for _, w := range []*httptest.ResponseRecorder{
		te.get(t, "/api/v1/limits"),
		te.post(t, "/api/v1/limits/refresh", ""),
	} {
		got := decodeLimits(t, w.Code, w.Body.Bytes())
		assert.False(t, got.Source.Enabled)
		assert.Equal(t, "off", got.Source.Outcome)
		assert.Empty(t, got.Accounts)
	}
}

func TestLimitsSwitchSignsInAndReportsRefusals(t *testing.T) {
	t.Setenv("FAKE_SWITCH_STATE", filepath.Join(t.TempDir(), "active"))
	te, _ := setupLimitsConfig(t, config.LimitsConfig{
		Command:       limitsScript(t, "print_crossbar.sh"),
		SwitchCommand: []string{limitsScript(t, "switch_fake.sh")},
	})
	w := te.post(t, "/api/v1/limits/refresh", "")
	before := decodeLimits(t, w.Code, w.Body.Bytes())
	signIn := func(body limitsBody, id string) (active, switchable bool, ok bool) {
		for _, a := range body.Accounts {
			if a.AccountID == id && a.SignIn != nil {
				return a.SignIn.Active, a.SignIn.Switchable, true
			}
		}
		return false, false, false
	}
	active, _, ok := signIn(before, "codex@1a2b3c4d")
	require.True(t, ok)
	assert.True(t, active)

	w = te.post(t, "/api/v1/limits/switch", `{"account_id":"codex@5e6f7a8b"}`)
	after := decodeLimits(t, w.Code, w.Body.Bytes())
	active, _, _ = signIn(after, "codex@5e6f7a8b")
	assert.True(t, active)
	_, switchable, _ := signIn(after, "codex@1a2b3c4d")
	assert.True(t, switchable)

	w = te.post(t, "/api/v1/limits/switch", `{"account_id":"codex@9f9f9f9f"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "Close the Codex session running in a terminal first.")
}

func TestLimitsSwitchOffWithoutACommand(t *testing.T) {
	te, _ := setupLimits(t, "print_crossbar.sh")
	w := te.post(t, "/api/v1/limits/switch", `{"account_id":"codex@1a2b3c4d"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestLimitHistoryServesStoredReadings(t *testing.T) {
	te, _ := setupLimits(t, "print_crossbar.sh")
	used, now := 35.0, time.Now().UTC()
	require.NoError(t, te.db.StorePlanLimitReading(t.Context(), db.PlanLimitReading{
		Samples: []db.PlanLimitSample{{
			AccountID: "codex@1a2b3c4d", ResourceKey: "weekly", FetchedAt: now.Add(-time.Second),
			Used: &used, ResetsAt: now.Add(24 * time.Hour), WindowSeconds: 604800,
		}},
		ObservedAt: now,
	}))

	w := te.get(t, "/api/v1/limits/history?account_id=codex@1a2b3c4d&resource=weekly&timezone=UTC")
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body)
	var got struct {
		WindowSeconds int    `json:"window_seconds"`
		Usage         string `json:"usage"`
		Slots         []struct {
			Percent *float64 `json:"percent"`
		} `json:"slots"`
		Windows []struct {
			Percent float64 `json:"percent"`
			Current bool    `json:"current"`
		} `json:"windows"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, 604800, got.WindowSeconds)
	assert.Equal(t, "available", got.Usage)
	require.Len(t, got.Windows, 1)
	assert.InDelta(t, 35, got.Windows[0].Percent, 0)
	assert.True(t, got.Windows[0].Current)
	assert.NotEmpty(t, got.Slots)

	w = te.get(t, "/api/v1/limits/history?account_id=nobody&resource=weekly")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"windows":[]`)
	assertStatus(t, te.get(t, "/api/v1/limits/history?account_id=codex@1a2b3c4d"), http.StatusBadRequest)
	assertStatus(t, setup(t).get(t, "/api/v1/limits/history?account_id=a&resource=weekly"), http.StatusNotFound)
}
