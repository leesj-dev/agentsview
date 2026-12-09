package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveSettingsLocalMachineName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGENTSVIEW_DATA_DIR", dir)
	cfg := Config{DataDir: dir, LocalMachineName: "initial-host"}

	require.NoError(t, cfg.SaveSettings(map[string]any{"local_machine_name": "  MacBook  "}))
	assert.Equal(t, "MacBook", cfg.LocalMachineName)

	reloaded, err := Load(nil)
	require.NoError(t, err)
	assert.Equal(t, "MacBook", reloaded.LocalMachineName)

	require.Error(t, cfg.SaveSettings(map[string]any{"local_machine_name": "   "}))
	require.Error(t, cfg.SaveSettings(map[string]any{"local_machine_name": 123}))
}

func TestSaveRemoteHostsRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGENTSVIEW_DATA_DIR", dir)
	cfg := Config{DataDir: dir}

	hosts := []RemoteHost{
		{
			Host:        "devbox-ssh",
			Transport:   RemoteTransportSSH,
			Destination: "dev@box.example.com",
			Interval:    15 * time.Minute,
		},
		{
			Host:      "devbox-http",
			Transport: RemoteTransportHTTP,
			URL:       "http://devbox.example.com:8080",
			Token:     "secret-token",
			Interval:  5 * time.Minute,
		},
	}
	require.NoError(t, cfg.SaveRemoteHosts(hosts))
	require.Len(t, cfg.RemoteHosts, 2)

	reloaded, err := Load(nil)
	require.NoError(t, err)
	require.Equal(t, hosts, reloaded.RemoteHosts)

	// Invalid configs must fail without overwriting the saved file.
	require.Error(t, cfg.SaveRemoteHosts([]RemoteHost{
		{Host: "dup", Transport: RemoteTransportSSH},
		{Host: "dup", Transport: RemoteTransportSSH},
	}))
	require.Error(t, cfg.SaveRemoteHosts([]RemoteHost{
		{Host: "bad-http", Transport: RemoteTransportHTTP, URL: "http://example.com:8080"},
	}))
	stillSaved, err := Load(nil)
	require.NoError(t, err)
	assert.Equal(t, hosts, stillSaved.RemoteHosts)

	// Saving an empty slice removes remote_hosts from config.toml.
	require.NoError(t, cfg.SaveRemoteHosts(nil))
	assert.Empty(t, cfg.RemoteHosts)

	raw, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "remote_hosts")
}
