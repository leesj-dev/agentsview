package mcp

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/mcpoauth"
	"go.kenn.io/agentsview/internal/service"
)

// TestHTTPHandler_OAuthGatewayUnreachableWhenDisabled verifies that when OAuth
// is disabled (the default), no OAuth metadata or registration/authorize/token
// endpoints are exposed and the existing bearer-token path is unchanged.
func TestHTTPHandler_OAuthGatewayUnreachableWhenDisabled(t *testing.T) {
	t.Parallel()
	d := dbtest.OpenTestDB(t)

	for _, tc := range []struct {
		name  string
		token string
	}{
		{"loopback_no_token", ""},
		{"static_bearer_token", "existing-bearer-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ts := httptest.NewServer(newHTTPHandler(ServeOptions{
				Service: service.NewDirectBackend(d, nil),
				Token:   tc.token,
			}))
			t.Cleanup(ts.Close)

			endpoints := []struct {
				method string
				path   string
			}{
				{http.MethodGet, "/.well-known/oauth-protected-resource"},
				{http.MethodGet, "/.well-known/oauth-protected-resource/mcp"},
				{http.MethodGet, "/.well-known/oauth-authorization-server"},
				{http.MethodPost, "/oauth/register"},
				{http.MethodGet, "/oauth/authorize"},
				{http.MethodPost, "/oauth/token"},
			}
			for _, ep := range endpoints {
				req, err := http.NewRequestWithContext(t.Context(), ep.method, ts.URL+ep.path, nil)
				require.NoError(t, err)
				resp, err := http.DefaultClient.Do(req)
				require.NoError(t, err)
				_ = resp.Body.Close()
				assert.NotEqual(t, http.StatusOK, resp.StatusCode, "%s %s must not serve OAuth when disabled", ep.method, ep.path)
				assert.NotEqual(t, http.StatusCreated, resp.StatusCode, "%s %s must not register clients when disabled", ep.method, ep.path)
				assert.NotEqual(t, http.StatusFound, resp.StatusCode, "%s %s must not redirect when disabled", ep.method, ep.path)
				if tc.token != "" {
					assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
					assert.Equal(t, "Bearer", resp.Header.Get("WWW-Authenticate"), "disabled OAuth must keep plain Bearer challenge")
				}
			}
		})
	}
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

// TestHTTPHandler_OAuthEndToEndMCPToolCall runs a full OAuth 2.0 + fake Google
// OIDC flow and connects a real StreamableHTTP MCP client with both the issued
// OAuth access token and the existing static bearer token.
func TestHTTPHandler_OAuthEndToEndMCPToolCall(t *testing.T) {
	t.Parallel()
	d := dbtest.OpenTestDB(t)
	dbtest.SeedSession(t, d, "oauth-test-sess", "demo-proj")

	// Spin up a minimal fake Google OIDC server.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	var oidcSrv *httptest.Server
	pendingNonce := ""
	oidcMux := http.NewServeMux()
	oidcMux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, map[string]any{
			"issuer":                 oidcSrv.URL,
			"authorization_endpoint": oidcSrv.URL + "/authorize",
			"token_endpoint":         oidcSrv.URL + "/token",
			"jwks_uri":               oidcSrv.URL + "/jwks",
		})
	})
	oidcMux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "k1",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}},
		})
	})
	oidcMux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pendingNonce = q.Get("nonce")
		dest, _ := url.Parse(q.Get("redirect_uri"))
		dq := dest.Query()
		dq.Set("code", "fake-google-code")
		dq.Set("state", q.Get("state"))
		dest.RawQuery = dq.Encode()
		http.Redirect(w, r, dest.String(), http.StatusFound)
	})
	oidcMux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1"})
		clm, _ := json.Marshal(map[string]any{
			"iss": oidcSrv.URL, "sub": "sub1", "aud": "g-client",
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"nonce": pendingNonce, "email": "owner@example.com", "email_verified": true,
		})
		in := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(clm)
		sum := sha256.Sum256([]byte(in))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, map[string]any{"id_token": in + "." + base64.RawURLEncoding.EncodeToString(sig)})
	})
	oidcSrv = httptest.NewServer(oidcMux)
	t.Cleanup(oidcSrv.Close)

	store, err := mcpoauth.OpenStore(t.Context(), filepath.Join(t.TempDir(), "oauth.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	var mcpHTTPHandler http.Handler
	mcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mcpHTTPHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(mcpSrv.Close)

	gw, err := mcpoauth.New(mcpoauth.Options{
		PublicURL:          mcpSrv.URL,
		GoogleClientID:     "g-client",
		GoogleClientSecret: "g-secret",
		AllowedEmails:      []string{"owner@example.com"},
		Store:              store,
		OIDCIssuer:         oidcSrv.URL,
		HTTPClient:         oidcSrv.Client(),
	})
	require.NoError(t, err)

	mcpHTTPHandler = newHTTPHandler(ServeOptions{
		Service: service.NewDirectBackend(d, nil),
		Token:   "legacy-static-bearer",
		OAuth:   gw,
		Now:     func() time.Time { return fixedNow },
	})

	// 1. Register client via DCR.
	redirectURI := "https://claude.ai/api/mcp/auth_callback"
	regBody, _ := json.Marshal(map[string]any{"redirect_uris": []string{redirectURI}})
	regReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, mcpSrv.URL+"/oauth/register", bytes.NewReader(regBody))
	require.NoError(t, err)
	regResp, err := http.DefaultClient.Do(regReq)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, regResp.StatusCode)
	var regOut struct {
		ClientID string `json:"client_id"`
	}
	require.NoError(t, json.UnmarshalRead(regResp.Body, &regOut))
	_ = regResp.Body.Close()

	// 2. Drive /oauth/authorize -> fake Google -> /oauth/callback.
	verifier := strings.Repeat("p", 64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	browser := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if strings.HasPrefix(req.URL.String(), redirectURI) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	authURL := mcpSrv.URL + "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(regOut.ClientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) +
		"&code_challenge=" + challenge + "&code_challenge_method=S256&scope=mcp:read+offline_access&state=st1"
	authReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, authURL, nil)
	require.NoError(t, err)
	authResp, err := browser.Do(authReq)
	require.NoError(t, err)
	_ = authResp.Body.Close()
	require.Equal(t, http.StatusFound, authResp.StatusCode)
	cbLoc, err := url.Parse(authResp.Header.Get("Location"))
	require.NoError(t, err)
	authCode := cbLoc.Query().Get("code")
	require.NotEmpty(t, authCode)

	// 3. Exchange code for OAuth access token.
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {regOut.ClientID},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	tokReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, mcpSrv.URL+"/oauth/token", strings.NewReader(form.Encode()))
	require.NoError(t, err)
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokResp, err := http.DefaultClient.Do(tokReq)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, tokResp.StatusCode)
	var tokOut struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.UnmarshalRead(tokResp.Body, &tokOut))
	_ = tokResp.Body.Close()
	require.NotEmpty(t, tokOut.AccessToken)

	// 4. Connect real MCP StreamableHTTP clients with BOTH the OAuth access
	// token and the static bearer token, and verify read-only tools work.
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"oauth_access_token", tokOut.AccessToken},
		{"static_bearer_token", "legacy-static-bearer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := mcp.NewClient(&mcp.Implementation{Name: "remote-connector", Version: "1.0"}, nil)
			transport := &mcp.StreamableClientTransport{
				Endpoint: mcpSrv.URL + "/mcp",
				HTTPClient: &http.Client{
					Transport: &bearerRoundTripper{base: http.DefaultTransport, token: tc.token},
				},
			}
			session, err := client.Connect(t.Context(), transport, nil)
			require.NoError(t, err)
			defer func() { _ = session.Close() }()
			// ChatGPT connectors speak only MCP 2026-07-28, which the
			// gateway must negotiate rather than fall back from.
			require.NotNil(t, session.InitializeResult())
			assert.Equal(t, "2026-07-28", session.InitializeResult().ProtocolVersion)

			tools, err := session.ListTools(t.Context(), nil)
			require.NoError(t, err)
			require.NotEmpty(t, tools.Tools)
			for _, tl := range tools.Tools {
				require.NotNil(t, tl.Annotations)
				assert.True(t, tl.Annotations.ReadOnlyHint, "MCP must stay read-only")
			}

			res, err := session.CallTool(t.Context(), callParams(ToolListSessions, map[string]any{"include_one_shot": true}))
			require.NoError(t, err)
			require.False(t, res.IsError)
		})
	}
}
