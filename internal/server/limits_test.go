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
	store := &deferredStore{}
	svc := planlimits.New(t.Context(), config.LimitsConfig{
		Command: limitsScript(t, script), Interval: time.Minute, Timeout: 10 * time.Second,
	}, store)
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
