package config

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPOAuthConfigValidate(t *testing.T) {
	t.Parallel()
	base := MCPOAuthConfig{
		Enabled:            true,
		PublicURL:          "https://mcp.example.com",
		GoogleClientID:     "client-id.apps.googleusercontent.com",
		GoogleClientSecret: "test-secret",
		AllowedEmails:      []string{"alice@example.com"},
	}
	with := func(mut func(*MCPOAuthConfig)) MCPOAuthConfig {
		c := base
		mut(&c)
		return c
	}

	tests := []struct {
		name    string
		config  MCPOAuthConfig
		wantErr string
	}{
		{name: "disabled_ignores_missing_fields", config: MCPOAuthConfig{Enabled: false, PublicURL: "http://bad.example.com"}},
		{name: "valid_https", config: base},
		{name: "valid_loopback_http", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "http://127.0.0.1:8085" })},
		{name: "valid_custom_redirects", config: with(func(c *MCPOAuthConfig) {
			c.AllowedRedirectURIs = []string{"https://claude.ai/api/mcp/auth_callback", "http://127.0.0.1:9000/cb"}
		})},
		{name: "missing_public_url", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "" }), wantErr: "public_url is required"},
		{name: "non_loopback_http_public_url", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "http://mcp.example.com" }), wantErr: "must use https"},
		{name: "public_url_with_path", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "https://mcp.example.com/sub" }), wantErr: "origin without a path"},
		{name: "public_url_with_query", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "https://mcp.example.com?x=1" }), wantErr: "query or fragment"},
		{name: "public_url_with_userinfo", config: with(func(c *MCPOAuthConfig) { c.PublicURL = "https://u:p@mcp.example.com" }), wantErr: "URL credentials"},
		{name: "missing_client_id", config: with(func(c *MCPOAuthConfig) { c.GoogleClientID = "" }), wantErr: "google_client_id is required"},
		{name: "missing_secret", config: with(func(c *MCPOAuthConfig) { c.GoogleClientSecret = "" }), wantErr: "google_client_secret"},
		{name: "multiple_secret_sources", config: with(func(c *MCPOAuthConfig) { c.GoogleClientSecretEnv = "GOOGLE_SECRET" }), wantErr: "set only one"},
		{name: "empty_allowed_emails", config: with(func(c *MCPOAuthConfig) { c.AllowedEmails = nil }), wantErr: "allowed_emails must list at least one"},
		{name: "invalid_email", config: with(func(c *MCPOAuthConfig) { c.AllowedEmails = []string{"not-an-email"} }), wantErr: "invalid email entry"},
		{name: "bad_redirect_uri_http", config: with(func(c *MCPOAuthConfig) { c.AllowedRedirectURIs = []string{"http://evil.example.com/cb"} }), wantErr: "must use https"},
		{name: "bad_redirect_uri_fragment", config: with(func(c *MCPOAuthConfig) {
			c.AllowedRedirectURIs = []string{"https://claude.ai/api/mcp/auth_callback#frag"}
		}), wantErr: "fragment"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.config.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestMCPOAuthConfigTOMLLoadAndSecrets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	secretFile := filepath.Join(t.TempDir(), "google.secret")
	require.NoError(t, os.WriteFile(secretFile, []byte("file-secret-value\n"), 0o600))

	cfg := loadMinimalWithConfig(t, map[string]any{
		"mcp_oauth": map[string]any{
			"enabled":                   true,
			"public_url":                " https://mcp.example.com/ ",
			"google_client_id":          " client-123 ",
			"google_client_secret_file": secretFile,
			"allowed_emails":            []string{" Alice@Example.COM ", "alice@example.com"},
		},
	})
	assert.True(t, cfg.MCPOAuth.Enabled)
	assert.Equal(t, "https://mcp.example.com", cfg.MCPOAuth.PublicURL)
	assert.Equal(t, "client-123", cfg.MCPOAuth.GoogleClientID)
	assert.Equal(t, "file-secret-value", cfg.MCPOAuth.ResolvedGoogleClientSecret())
	assert.Equal(t, []string{"alice@example.com"}, cfg.MCPOAuth.AllowedEmails)
	assert.Equal(t, DefaultMCPOAuthRedirectURIs, cfg.MCPOAuth.EffectiveAllowedRedirectURIs())

	// MCPOAuth secrets and emails must never serialize into Config JSON.
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "file-secret-value")
	assert.NotContains(t, string(raw), "alice@example.com")
	assert.NotContains(t, string(raw), "mcp_oauth")
}

func TestMCPOAuthConfigEnvSecret(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TEST_MCP_OAUTH_SECRET", "env-secret-value")
	cfg := loadMinimalWithConfig(t, map[string]any{
		"mcp_oauth": map[string]any{
			"enabled":                  true,
			"public_url":               "https://mcp.example.com",
			"google_client_id":         "client-123",
			"google_client_secret_env": "TEST_MCP_OAUTH_SECRET",
			"allowed_emails":           []string{"user@example.com"},
		},
	})
	assert.Equal(t, "env-secret-value", cfg.MCPOAuth.ResolvedGoogleClientSecret())
}

func TestMCPOAuthConfigDisabledByDefault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := loadMinimalWithConfig(t, map[string]any{})
	assert.False(t, cfg.MCPOAuth.Enabled)
}
