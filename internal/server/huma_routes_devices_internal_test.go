package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/parser"
	"go.kenn.io/agentsview/internal/remotesource"
	"go.kenn.io/agentsview/internal/remotesync"
)

func newDeviceTestServer(t *testing.T, mutateCfg func(*config.Config)) (*Server, *db.DB) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(t.Context(), dir+"/sessions.db")
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	cfg := config.Config{
		DataDir:          dir,
		Host:             "127.0.0.1",
		Port:             8080,
		InstallationID:   "0123456789abcdef0123456789abcdef",
		LocalMachineName: "test-macbook.local",
	}
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	require.NoError(t, database.SetSyncState(t.Context(), db.MachineLabelKeyPrefix+cfg.InstallationID, cfg.LocalMachineName))
	s := New(cfg, database, nil)
	return s, database
}

func doDeviceJSON(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:8080"+path, &buf)
	req.Host = "127.0.0.1:8080"
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestDevicesListAndLabelUpdates(t *testing.T) {
	s, database := newDeviceTestServer(t, func(cfg *config.Config) {
		cfg.RemoteHosts = []config.RemoteHost{
			{
				Host:        "devbox",
				Transport:   config.RemoteTransportSSH,
				Destination: "dev@devbox.example",
				Interval:    10 * time.Minute,
			},
		}
	})
	require.NoError(t, database.UpsertSession(t.Context(), db.Session{
		ID:      "legacy-sess",
		Project: "demo",
		Machine: "old-workstation",
		Agent:   "claude",
	}))

	w := doDeviceJSON(t, s, http.MethodGet, "/api/v1/settings/devices", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp devicesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.LocalEditable)
	require.Len(t, resp.Devices, 3)
	assert.True(t, resp.Devices[0].IsLocal)
	assert.Equal(t, "test-macbook.local", resp.Devices[0].Label)
	assert.Equal(t, "devbox", resp.Devices[1].ID)
	require.NotNil(t, resp.Devices[1].RemoteHost)
	assert.Equal(t, "ssh", resp.Devices[1].RemoteHost.Transport)
	assert.Equal(t, "10m0s", resp.Devices[1].RemoteHost.Interval)
	assert.Equal(t, "old-workstation", resp.Devices[2].ID)

	// Rename local machine -> persists to config.toml and SQLite machine_label.
	w = doDeviceJSON(t, s, http.MethodPut, "/api/v1/settings/devices/"+s.cfg.InstallationID+"/label", map[string]string{
		"label": "MacBook",
	})
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "MacBook", resp.Devices[0].Label)
	assert.Equal(t, "MacBook", s.cfg.LocalMachineName)

	t.Setenv("AGENTSVIEW_DATA_DIR", s.cfg.DataDir)
	reloaded, err := config.Load(nil)
	require.NoError(t, err)
	assert.Equal(t, "MacBook", reloaded.LocalMachineName)

	labels, err := database.GetMachineLabels(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "MacBook", labels[s.cfg.InstallationID])

	// Blank local name is rejected.
	w = doDeviceJSON(t, s, http.MethodPut, "/api/v1/settings/devices/"+s.cfg.InstallationID+"/label", map[string]string{
		"label": "   ",
	})
	assert.Equal(t, http.StatusBadRequest, w.Code)

	// Rename non-local machine, then reset with empty label.
	w = doDeviceJSON(t, s, http.MethodPut, "/api/v1/settings/devices/old-workstation/label", map[string]string{
		"label": "Linux Desk",
	})
	require.Equal(t, http.StatusOK, w.Code)
	labels, err = database.GetMachineLabels(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "Linux Desk", labels["old-workstation"])

	w = doDeviceJSON(t, s, http.MethodPut, "/api/v1/settings/devices/old-workstation/label", map[string]string{
		"label": "",
	})
	require.Equal(t, http.StatusOK, w.Code)
	labels, err = database.GetMachineLabels(t.Context())
	require.NoError(t, err)
	_, exists := labels["old-workstation"]
	assert.False(t, exists)
}

func TestRemoteHostsCRUDAndTokenPreservation(t *testing.T) {
	s, database := newDeviceTestServer(t, nil)

	// Create SSH remote host with display label.
	w := doDeviceJSON(t, s, http.MethodPost, "/api/v1/settings/remote-hosts", map[string]any{
		"host":        "gpu-box",
		"label":       "GPU Server",
		"transport":   "ssh",
		"destination": "ubuntu@gpu.example.net",
		"interval":    "15m",
	})
	require.Equal(t, http.StatusOK, w.Code)
	var resp devicesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Devices, 2)
	assert.Equal(t, "GPU Server", resp.Devices[1].Label)
	require.NotNil(t, resp.Devices[1].RemoteHost)
	assert.Equal(t, "ubuntu@gpu.example.net", resp.Devices[1].RemoteHost.Destination)

	// Duplicate host returns 409.
	w = doDeviceJSON(t, s, http.MethodPost, "/api/v1/settings/remote-hosts", map[string]any{
		"host":      "gpu-box",
		"transport": "ssh",
	})
	assert.Equal(t, http.StatusConflict, w.Code)

	// Create HTTP remote host with token.
	w = doDeviceJSON(t, s, http.MethodPost, "/api/v1/settings/remote-hosts", map[string]any{
		"host":      "office-mac",
		"transport": "http",
		"url":       "http://office.example.net:8080",
		"token":     "top-secret",
	})
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "top-secret")

	// Update HTTP host without sending token -> preserves saved token.
	w = doDeviceJSON(t, s, http.MethodPut, "/api/v1/settings/remote-hosts/office-mac", map[string]any{
		"label":     "Office Mac",
		"transport": "http",
		"url":       "http://office2.example.net:8080",
		"interval":  "5m",
	})
	require.Equal(t, http.StatusOK, w.Code)
	t.Setenv("AGENTSVIEW_DATA_DIR", s.cfg.DataDir)
	reloaded, err := config.Load(nil)
	require.NoError(t, err)
	require.Len(t, reloaded.RemoteHosts, 2)
	assert.Equal(t, "top-secret", reloaded.RemoteHosts[1].Token)
	assert.Equal(t, "http://office2.example.net:8080", reloaded.RemoteHosts[1].URL)

	labels, err := database.GetMachineLabels(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "Office Mac", labels["office-mac"])

	// Delete remote host.
	w = doDeviceJSON(t, s, http.MethodDelete, "/api/v1/settings/remote-hosts/gpu-box", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.Len(t, s.cfg.RemoteHosts, 1)
	assert.Equal(t, "office-mac", s.cfg.RemoteHosts[0].Host)

	// Deleting missing host returns 404.
	w = doDeviceJSON(t, s, http.MethodDelete, "/api/v1/settings/remote-hosts/missing", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestRemoteHostConnectionTest(t *testing.T) {
	s, _ := newDeviceTestServer(t, func(cfg *config.Config) {
		cfg.RemoteHosts = []config.RemoteHost{
			{
				Host:      "office",
				Transport: config.RemoteTransportHTTP,
				URL:       "http://office.example.net:8080",
				Token:     "saved-token",
			},
		}
	})

	orig := testRemoteHostSource
	t.Cleanup(func() { testRemoteHostSource = orig })

	var captured config.RemoteHost
	testRemoteHostSource = func(_ context.Context, rh config.RemoteHost, _ remotesource.Options) (remotesync.TargetSet, error) {
		captured = rh
		return remotesync.TargetSet{
			Dirs: map[parser.AgentType][]string{
				parser.AgentClaude: {"/home/dev/.claude/projects"},
				parser.AgentCodex:  {"/home/dev/.codex/sessions"},
			},
		}, nil
	}

	// Testing saved HTTP host without passing token reuses saved token.
	w := doDeviceJSON(t, s, http.MethodPost, "/api/v1/settings/remote-hosts/test", map[string]any{
		"host":      "office",
		"transport": "http",
		"url":       "http://office.example.net:8080",
	})
	require.Equal(t, http.StatusOK, w.Code)
	var testResp remoteHostTestResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &testResp))
	assert.True(t, testResp.OK)
	assert.Equal(t, 2, testResp.AgentCount)
	assert.Equal(t, "saved-token", captured.Token)

	// Failure branch reports OK=false with the error text.
	testRemoteHostSource = func(_ context.Context, _ config.RemoteHost, _ remotesource.Options) (remotesync.TargetSet, error) {
		return remotesync.TargetSet{}, errors.New("ssh: permission denied")
	}
	w = doDeviceJSON(t, s, http.MethodPost, "/api/v1/settings/remote-hosts/test", map[string]any{
		"host":        "devbox",
		"transport":   "ssh",
		"destination": "user@devbox.example",
	})
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &testResp))
	assert.False(t, testResp.OK)
	assert.Equal(t, "ssh: permission denied", testResp.Error)
}
