package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultMCPOAuthRedirectURIs lists the exact OAuth callback URIs accepted by
// Dynamic Client Registration when [mcp_oauth] allowed_redirect_uris is unset.
var DefaultMCPOAuthRedirectURIs = []string{
	"https://claude.ai/api/mcp/auth_callback",
	"https://claude.com/api/mcp/auth_callback",
	"https://chatgpt.com/connector_platform_oauth_redirect",
}

// MCPOAuthConfig configures the optional OAuth 2.0 gateway for remote MCP
// clients (such as claude.ai and ChatGPT custom connectors). Disabled by
// default; all fields are hidden from the web settings JSON API.
type MCPOAuthConfig struct {
	Enabled                bool     `json:"-" toml:"enabled"`
	PublicURL              string   `json:"-" toml:"public_url"`
	GoogleClientID         string   `json:"-" toml:"google_client_id"`
	GoogleClientSecret     string   `json:"-" toml:"google_client_secret"`
	GoogleClientSecretEnv  string   `json:"-" toml:"google_client_secret_env"`
	GoogleClientSecretFile string   `json:"-" toml:"google_client_secret_file"`
	AllowedEmails          []string `json:"-" toml:"allowed_emails"`
	AllowedRedirectURIs    []string `json:"-" toml:"allowed_redirect_uris"`

	// googleClientSecret holds the resolved secret from google_client_secret_file.
	googleClientSecret string
}

// ResolvedGoogleClientSecret returns the effective Google OAuth client secret
// from google_client_secret_file, google_client_secret_env, or inline
// google_client_secret.
func (c MCPOAuthConfig) ResolvedGoogleClientSecret() string {
	if c.googleClientSecret != "" {
		return c.googleClientSecret
	}
	if env := strings.TrimSpace(c.GoogleClientSecretEnv); env != "" {
		return strings.TrimSpace(os.Getenv(env))
	}
	return strings.TrimSpace(c.GoogleClientSecret)
}

// EffectiveAllowedRedirectURIs returns AllowedRedirectURIs when explicitly
// configured, or a copy of DefaultMCPOAuthRedirectURIs otherwise.
func (c MCPOAuthConfig) EffectiveAllowedRedirectURIs() []string {
	if len(c.AllowedRedirectURIs) > 0 {
		return append([]string(nil), c.AllowedRedirectURIs...)
	}
	return append([]string(nil), DefaultMCPOAuthRedirectURIs...)
}

// NormalizedAllowedEmails returns deduplicated lowercase allowed emails.
func (c MCPOAuthConfig) NormalizedAllowedEmails() []string {
	out := make([]string, 0, len(c.AllowedEmails))
	seen := make(map[string]struct{}, len(c.AllowedEmails))
	for _, raw := range c.AllowedEmails {
		e := strings.ToLower(strings.TrimSpace(raw))
		if e == "" {
			continue
		}
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	return out
}

// Validate checks [mcp_oauth] settings when enabled.
func (c MCPOAuthConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if err := validateMCPOAuthPublicURL(c.PublicURL); err != nil {
		return err
	}
	if strings.TrimSpace(c.GoogleClientID) == "" {
		return errors.New("[mcp_oauth] google_client_id is required when enabled")
	}
	secretSources := 0
	if strings.TrimSpace(c.GoogleClientSecret) != "" {
		secretSources++
	}
	if strings.TrimSpace(c.GoogleClientSecretEnv) != "" {
		secretSources++
	}
	if strings.TrimSpace(c.GoogleClientSecretFile) != "" {
		secretSources++
	}
	if secretSources == 0 {
		return errors.New("[mcp_oauth] google_client_secret, google_client_secret_env, or google_client_secret_file is required when enabled")
	}
	if secretSources > 1 {
		return errors.New("[mcp_oauth] set only one of google_client_secret, google_client_secret_env, and google_client_secret_file")
	}
	if len(c.AllowedEmails) == 0 {
		return errors.New("[mcp_oauth] allowed_emails must list at least one email when enabled")
	}
	for _, raw := range c.AllowedEmails {
		e := strings.TrimSpace(raw)
		if !isValidAllowlistEmail(e) {
			return errors.New("[mcp_oauth] allowed_emails contains an invalid email entry")
		}
	}
	for _, raw := range c.AllowedRedirectURIs {
		if err := ValidateMCPOAuthRedirectURI(raw); err != nil {
			return fmt.Errorf("[mcp_oauth] allowed_redirect_uris: %w", err)
		}
	}
	return nil
}

func resolveMCPOAuthSecrets(c *MCPOAuthConfig) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if !c.Enabled {
		return nil
	}
	c.PublicURL = strings.TrimRight(strings.TrimSpace(c.PublicURL), "/")
	c.AllowedEmails = c.NormalizedAllowedEmails()
	if strings.TrimSpace(c.GoogleClientSecretFile) != "" {
		secret, err := readSettingSecretFile("[mcp_oauth] google_client_secret_file", c.GoogleClientSecretFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(secret) == "" {
			return errors.New("[mcp_oauth] google_client_secret_file is empty")
		}
		c.googleClientSecret = strings.TrimSpace(secret)
		return nil
	}
	if strings.TrimSpace(c.GoogleClientSecretEnv) != "" && c.ResolvedGoogleClientSecret() == "" {
		return fmt.Errorf("[mcp_oauth] environment variable %q named by google_client_secret_env is empty", strings.TrimSpace(c.GoogleClientSecretEnv))
	}
	return nil
}

func validateMCPOAuthPublicURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("[mcp_oauth] public_url is required when enabled")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("[mcp_oauth] invalid public_url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (scheme != "http" || !isLoopbackHost(u.Hostname())) {
		return errors.New("[mcp_oauth] public_url must use https (or http on loopback for local testing)")
	}
	if u.Host == "" {
		return errors.New("[mcp_oauth] public_url must include a host")
	}
	if u.User != nil {
		return errors.New("[mcp_oauth] public_url must not contain URL credentials")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(trimmed, "#") {
		return errors.New("[mcp_oauth] public_url must not contain a query or fragment")
	}
	if p := strings.TrimRight(u.Path, "/"); p != "" {
		return errors.New("[mcp_oauth] public_url must be an origin without a path")
	}
	return nil
}

// ValidateMCPOAuthRedirectURI validates a single OAuth redirect URI: it must be
// an absolute HTTPS URL (or HTTP loopback URL for local testing) with no
// userinfo and no fragment.
func ValidateMCPOAuthRedirectURI(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed != raw {
		return errors.New("redirect_uri must be non-empty without surrounding whitespace")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid redirect_uri: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (scheme != "http" || !isLoopbackHost(u.Hostname())) {
		return errors.New("redirect_uri must use https (or http on loopback)")
	}
	if u.Host == "" {
		return errors.New("redirect_uri must include a host")
	}
	if u.User != nil {
		return errors.New("redirect_uri must not contain credentials")
	}
	if u.Fragment != "" || u.RawFragment != "" || strings.Contains(trimmed, "#") {
		return errors.New("redirect_uri must not contain a fragment")
	}
	return nil
}

func isValidAllowlistEmail(email string) bool {
	if email == "" || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	local, domain, ok := strings.Cut(email, "@")
	return ok && local != "" && domain != "" && !strings.Contains(domain, "@") && strings.Contains(domain, ".")
}

func mergeMCPOAuthTOML(dst *MCPOAuthConfig, src MCPOAuthConfig, meta toml.MetaData) {
	if meta.IsDefined("mcp_oauth", "enabled") {
		dst.Enabled = src.Enabled
	}
	if meta.IsDefined("mcp_oauth", "public_url") {
		dst.PublicURL = strings.TrimSpace(src.PublicURL)
	}
	if meta.IsDefined("mcp_oauth", "google_client_id") {
		dst.GoogleClientID = strings.TrimSpace(src.GoogleClientID)
	}
	if meta.IsDefined("mcp_oauth", "google_client_secret") {
		dst.GoogleClientSecret = strings.TrimSpace(src.GoogleClientSecret)
	}
	if meta.IsDefined("mcp_oauth", "google_client_secret_env") {
		dst.GoogleClientSecretEnv = strings.TrimSpace(src.GoogleClientSecretEnv)
	}
	if meta.IsDefined("mcp_oauth", "google_client_secret_file") {
		dst.GoogleClientSecretFile = strings.TrimSpace(src.GoogleClientSecretFile)
	}
	if meta.IsDefined("mcp_oauth", "allowed_emails") {
		dst.AllowedEmails = make([]string, 0, len(src.AllowedEmails))
		for _, e := range src.AllowedEmails {
			dst.AllowedEmails = append(dst.AllowedEmails, strings.TrimSpace(e))
		}
	}
	if meta.IsDefined("mcp_oauth", "allowed_redirect_uris") {
		dst.AllowedRedirectURIs = make([]string, 0, len(src.AllowedRedirectURIs))
		for _, u := range src.AllowedRedirectURIs {
			dst.AllowedRedirectURIs = append(dst.AllowedRedirectURIs, strings.TrimSpace(u))
		}
	}
}
