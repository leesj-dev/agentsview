package mcpoauth

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeOIDCProvider simulates Google OpenID Connect discovery, JWKS,
// authorization redirect, and token exchange with RS256-signed ID tokens.
type fakeOIDCProvider struct {
	t            *testing.T
	server       *httptest.Server
	key          *rsa.PrivateKey
	kid          string
	clientID     string
	clientSecret string

	mu            sync.Mutex
	email         string
	emailVerified any // bool or non-bool for negative tests
	tamperSig     bool
	overrideNonce string
	overrideAud   string
	pending       map[string]fakeOIDCAuth
}

type fakeOIDCAuth struct {
	nonce         string
	codeChallenge string
	redirectURI   string
}

func newFakeOIDCProvider(t *testing.T, clientID, clientSecret string) *fakeOIDCProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	p := &fakeOIDCProvider{
		t:             t,
		key:           key,
		kid:           "test-key-1",
		clientID:      clientID,
		clientSecret:  clientSecret,
		email:         "alice@example.com",
		emailVerified: true,
		pending:       make(map[string]fakeOIDCAuth),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                 p.server.URL,
			"authorization_endpoint": p.server.URL + "/authorize",
			"token_endpoint":         p.server.URL + "/token",
			"jwks_uri":               p.server.URL + "/jwks",
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		eBytes := big.NewInt(int64(p.key.E)).Bytes()
		writeJSON(w, http.StatusOK, map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"use": "sig",
				"alg": "RS256",
				"kid": p.kid,
				"n":   base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(eBytes),
			}},
		})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != p.clientID {
			http.Error(w, "wrong client_id", http.StatusBadRequest)
			return
		}
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "missing upstream PKCE", http.StatusBadRequest)
			return
		}
		code := "google-code-" + q.Get("state")
		p.mu.Lock()
		p.pending[code] = fakeOIDCAuth{
			nonce:         q.Get("nonce"),
			codeChallenge: q.Get("code_challenge"),
			redirectURI:   q.Get("redirect_uri"),
		}
		p.mu.Unlock()

		dest, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect", http.StatusBadRequest)
			return
		}
		dq := dest.Query()
		dq.Set("code", code)
		dq.Set("state", q.Get("state"))
		dest.RawQuery = dq.Encode()
		http.Redirect(w, r, dest.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.PostForm.Get("client_id") != p.clientID || r.PostForm.Get("client_secret") != p.clientSecret {
			http.Error(w, "invalid client", http.StatusUnauthorized)
			return
		}
		code := r.PostForm.Get("code")
		p.mu.Lock()
		auth, ok := p.pending[code]
		delete(p.pending, code)
		email := p.email
		verified := p.emailVerified
		tamper := p.tamperSig
		overrideNonce := p.overrideNonce
		overrideAud := p.overrideAud
		p.mu.Unlock()
		if !ok {
			http.Error(w, "unknown code", http.StatusBadRequest)
			return
		}
		if r.PostForm.Get("redirect_uri") != auth.redirectURI {
			http.Error(w, "redirect mismatch", http.StatusBadRequest)
			return
		}
		if pkceS256(r.PostForm.Get("code_verifier")) != auth.codeChallenge {
			http.Error(w, "upstream PKCE mismatch", http.StatusBadRequest)
			return
		}
		nonce := auth.nonce
		if overrideNonce != "" {
			nonce = overrideNonce
		}
		aud := p.clientID
		if overrideAud != "" {
			aud = overrideAud
		}
		idToken := p.signIDToken(map[string]any{
			"iss":            p.server.URL,
			"sub":            "google-sub-123",
			"aud":            aud,
			"exp":            time.Now().Add(10 * time.Minute).Unix(),
			"iat":            time.Now().Unix(),
			"nonce":          nonce,
			"email":          email,
			"email_verified": verified,
		}, tamper)
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": "google-access-token",
			"token_type":   "Bearer",
			"id_token":     idToken,
		})
	})

	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

func (p *fakeOIDCProvider) signIDToken(claims map[string]any, tamper bool) string {
	p.t.Helper()
	hdrJSON, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": p.kid})
	require.NoError(p.t, err)
	claimsJSON, err := json.Marshal(claims)
	require.NoError(p.t, err)
	h := base64.RawURLEncoding.EncodeToString(hdrJSON)
	c := base64.RawURLEncoding.EncodeToString(claimsJSON)
	signingInput := h + "." + c
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
	require.NoError(p.t, err)
	if tamper {
		sig[0] ^= 0xff
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

type testGatewayHarness struct {
	t          *testing.T
	oidc       *fakeOIDCProvider
	store      *Store
	gw         *Gateway
	server     *httptest.Server
	clockMu    sync.Mutex
	currentNow time.Time
}

func newTestGatewayHarness(t *testing.T, staticToken string, allowedEmails []string, allowedRedirects []string) *testGatewayHarness {
	t.Helper()
	oidc := newFakeOIDCProvider(t, "google-client-id", "google-client-secret")
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "oauth.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	h := &testGatewayHarness{
		t:          t,
		oidc:       oidc,
		store:      store,
		currentNow: time.Now().UTC(),
	}
	nowFn := func() time.Time {
		h.clockMu.Lock()
		defer h.clockMu.Unlock()
		return h.currentNow
	}

	// Start server first so we know its loopback URL for public_url.
	var handler http.Handler
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(h.server.Close)

	gw, err := New(Options{
		PublicURL:           h.server.URL,
		GoogleClientID:      "google-client-id",
		GoogleClientSecret:  "google-client-secret",
		AllowedEmails:       allowedEmails,
		AllowedRedirectURIs: allowedRedirects,
		Store:               store,
		OIDCIssuer:          oidc.server.URL,
		HTTPClient:          oidc.server.Client(),
		Now:                 nowFn,
		AccessTokenTTL:      10 * time.Minute,
		RefreshTokenTTL:     24 * time.Hour,
	})
	require.NoError(t, err)
	h.gw = gw

	mcpOK := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "mcp-ok"})
	})
	handler = gw.Handler(mcpOK, staticToken)
	return h
}

func (h *testGatewayHarness) advance(d time.Duration) {
	h.clockMu.Lock()
	defer h.clockMu.Unlock()
	h.currentNow = h.currentNow.Add(d)
}

func (h *testGatewayHarness) registerClient(t *testing.T, payload map[string]any) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.server.URL+"/oauth/register", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	require.NoError(t, json.UnmarshalRead(resp.Body, &out))
	return resp.StatusCode, out
}

// runAuthorizeFlow drives /oauth/authorize -> fake Google OIDC -> /oauth/callback
// and returns the final redirect Location pointing at the client's redirect_uri.
func (h *testGatewayHarness) runAuthorizeFlow(t *testing.T, clientID, redirectURI, state, challenge, scope, resource string) *url.URL {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			// Stop once the gateway redirects back to the OAuth client's callback.
			if strings.HasPrefix(req.URL.String(), redirectURI) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	u, err := url.Parse(h.server.URL + "/oauth/authorize")
	require.NoError(t, err)
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if scope != "" {
		q.Set("scope", scope)
	}
	if resource != "" {
		q.Set("resource", resource)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, u.String(), nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusFound, resp.StatusCode)
	loc, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	return loc
}

func (h *testGatewayHarness) postToken(t *testing.T, form url.Values, basicUser, basicPass string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.server.URL+"/oauth/token", strings.NewReader(form.Encode()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basicUser != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	require.NoError(t, json.UnmarshalRead(resp.Body, &out))
	return resp.StatusCode, out
}

func (h *testGatewayHarness) callMCP(t *testing.T, path, authHeader string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.server.URL+path, strings.NewReader(`{}`))
	require.NoError(t, err)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func TestGatewayMetadataEndpoints(t *testing.T) {
	t.Parallel()
	h := newTestGatewayHarness(t, "static-secret", []string{"alice@example.com"}, nil)

	// Protected resource metadata at root and /mcp
	for _, tc := range []struct {
		path         string
		wantResource string
	}{
		{"/.well-known/oauth-protected-resource", h.server.URL},
		{"/.well-known/oauth-protected-resource/mcp", h.server.URL + "/mcp"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+tc.path, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var meta map[string]any
		require.NoError(t, json.UnmarshalRead(resp.Body, &meta))
		assert.Equal(t, tc.wantResource, meta["resource"])
		assert.Equal(t, []any{h.server.URL}, meta["authorization_servers"])
	}

	// Authorization server metadata, including the paths ChatGPT probes
	// directly.
	for _, path := range []string{
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/mcp",
		"/.well-known/openid-configuration",
		"/.well-known/openid-configuration/mcp",
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+path, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		require.Equal(t, http.StatusOK, resp.StatusCode, path)
		var asMeta map[string]any
		require.NoError(t, json.UnmarshalRead(resp.Body, &asMeta))
		assert.Equal(t, h.server.URL, asMeta["issuer"], path)
		assert.Equal(t, h.server.URL+"/oauth/authorize", asMeta["authorization_endpoint"], path)
		assert.Equal(t, h.server.URL+"/oauth/token", asMeta["token_endpoint"], path)
		assert.Equal(t, h.server.URL+"/oauth/register", asMeta["registration_endpoint"], path)
		assert.Equal(t, []any{"S256"}, asMeta["code_challenge_methods_supported"], path)
		assert.Equal(t, true, asMeta["authorization_response_iss_parameter_supported"], path)
	}
}

func TestGatewayPathPrefixPublicURL(t *testing.T) {
	t.Parallel()
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "oauth.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	const publicURL = "https://mcp.example.com/agentsview"
	gw, err := New(Options{
		PublicURL:          publicURL + "/",
		GoogleClientID:     "google-client-id",
		GoogleClientSecret: "google-client-secret",
		AllowedEmails:      []string{"alice@example.com"},
		Store:              store,
	})
	require.NoError(t, err)
	handler := gw.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), "static-secret")
	do := func(method, path, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://mcp.example.com"+path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// The prefix may arrive intact, be stripped by the proxy, or be inserted
	// after the well-known segment as RFC 8414 and RFC 9728 specify.
	for _, path := range []string{
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/agentsview",
		"/agentsview/.well-known/oauth-authorization-server",
	} {
		rec := do(http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, path)
		var meta map[string]any
		require.NoError(t, json.UnmarshalRead(rec.Body, &meta))
		assert.Equal(t, publicURL, meta["issuer"], path)
		assert.Equal(t, publicURL+"/oauth/token", meta["token_endpoint"], path)
	}

	rec := do(http.MethodPost, "/agentsview/mcp", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("WWW-Authenticate"),
		`resource_metadata="https://mcp.example.com/.well-known/oauth-protected-resource/agentsview/mcp"`)
	assert.Equal(t, http.StatusOK, do(http.MethodPost, "/agentsview/mcp", "static-secret").Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodPost, "/other/mcp", "static-secret").Code)
}

func TestGatewayFullFlowRefreshExpiryAndStaticBearerCoexistence(t *testing.T) {
	t.Parallel()
	h := newTestGatewayHarness(t, "static-bearer-token", []string{"Alice@Example.com"}, nil)

	// Unauthenticated request gets 401 with resource_metadata challenge.
	unauth := h.callMCP(t, "/mcp", "")
	defer func() { _ = unauth.Body.Close() }()
	assert.Equal(t, http.StatusUnauthorized, unauth.StatusCode)
	assert.Contains(t, unauth.Header.Get("WWW-Authenticate"), `resource_metadata="`+h.server.URL+`/.well-known/oauth-protected-resource/mcp"`)

	// Existing static bearer token continues to work alongside OAuth.
	staticResp := h.callMCP(t, "/mcp", "Bearer static-bearer-token")
	defer func() { _ = staticResp.Body.Close() }()
	assert.Equal(t, http.StatusOK, staticResp.StatusCode)

	// Dynamic Client Registration for claude.ai callback.
	redirectURI := "https://claude.ai/api/mcp/auth_callback"
	code, reg := h.registerClient(t, map[string]any{
		"client_name":                "Claude Connector",
		"redirect_uris":              []string{redirectURI},
		"token_endpoint_auth_method": "none",
	})
	require.Equal(t, http.StatusCreated, code)
	clientID, _ := reg["client_id"].(string)
	require.NotEmpty(t, clientID)

	// Full authorize -> Google OIDC -> callback flow with PKCE S256 and offline_access.
	verifier := strings.Repeat("v", 64)
	challenge := pkceS256(verifier)
	cbURL := h.runAuthorizeFlow(t, clientID, redirectURI, "client-state-1", challenge, "mcp:read offline_access", h.server.URL+"/mcp")
	assert.Equal(t, "client-state-1", cbURL.Query().Get("state"))
	authCode := cbURL.Query().Get("code")
	require.NotEmpty(t, authCode)

	// Exchange code for access + refresh tokens.
	status, tok := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
		"resource":      {h.server.URL + "/mcp"},
	}, "", "")
	require.Equal(t, http.StatusOK, status)
	access1, _ := tok["access_token"].(string)
	refresh1, _ := tok["refresh_token"].(string)
	require.NotEmpty(t, access1)
	require.NotEmpty(t, refresh1)
	assert.Equal(t, "Bearer", tok["token_type"])
	assert.Equal(t, "mcp:read offline_access", tok["scope"])

	// Replaying the same authorization code must fail.
	replayStatus, replayErr := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, replayStatus)
	assert.Equal(t, "invalid_grant", replayErr["error"])

	// Issued access token works on /mcp.
	okResp := h.callMCP(t, "/mcp", "Bearer "+access1)
	defer func() { _ = okResp.Body.Close() }()
	assert.Equal(t, http.StatusOK, okResp.StatusCode)

	// Expire access token and confirm it is rejected with 401 + invalid_token.
	h.advance(11 * time.Minute)
	expResp := h.callMCP(t, "/mcp", "Bearer "+access1)
	defer func() { _ = expResp.Body.Close() }()
	assert.Equal(t, http.StatusUnauthorized, expResp.StatusCode)
	assert.Contains(t, expResp.Header.Get("WWW-Authenticate"), `error="invalid_token"`)

	// Refresh token rotates and issues a fresh working access token.
	refStatus, refTok := h.postToken(t, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refresh1},
	}, "", "")
	require.Equal(t, http.StatusOK, refStatus)
	access2, _ := refTok["access_token"].(string)
	refresh2, _ := refTok["refresh_token"].(string)
	require.NotEmpty(t, access2)
	require.NotEmpty(t, refresh2)
	assert.NotEqual(t, access1, access2)
	assert.NotEqual(t, refresh1, refresh2)

	okResp2 := h.callMCP(t, "/mcp", "Bearer "+access2)
	defer func() { _ = okResp2.Body.Close() }()
	assert.Equal(t, http.StatusOK, okResp2.StatusCode)

	// Reusing the rotated (revoked) refresh token fails.
	oldRefStatus, oldRefErr := h.postToken(t, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refresh1},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, oldRefStatus)
	assert.Equal(t, "invalid_grant", oldRefErr["error"])

	// Expired refresh token fails.
	h.advance(25 * time.Hour)
	expRefStatus, expRefErr := h.postToken(t, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refresh2},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, expRefStatus)
	assert.Equal(t, "invalid_grant", expRefErr["error"])
}

func TestGatewayAllowlistAndEmailVerifiedChecks(t *testing.T) {
	h := newTestGatewayHarness(t, "", []string{"alice@example.com"}, nil)
	redirectURI := "https://claude.ai/api/mcp/auth_callback"
	code, reg := h.registerClient(t, map[string]any{"redirect_uris": []string{redirectURI}})
	require.Equal(t, http.StatusCreated, code)
	clientID := reg["client_id"].(string)

	verifier := strings.Repeat("a", 64)
	challenge := pkceS256(verifier)

	cases := []struct {
		name      string
		email     string
		verified  any
		tamperSig bool
		wantCode  bool
	}{
		{"allowed_verified", "alice@example.com", true, false, true},
		{"allowed_case_insensitive", "ALICE@EXAMPLE.COM", true, false, true},
		{"disallowed_email", "bob@example.com", true, false, false},
		{"unverified_false", "alice@example.com", false, false, false},
		{"unverified_string_true", "alice@example.com", "true", false, false},
		{"tampered_id_token_signature", "alice@example.com", true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.oidc.mu.Lock()
			h.oidc.email = tc.email
			h.oidc.emailVerified = tc.verified
			h.oidc.tamperSig = tc.tamperSig
			h.oidc.mu.Unlock()

			cb := h.runAuthorizeFlow(t, clientID, redirectURI, "st-"+tc.name, challenge, "mcp:read", "")
			assert.Equal(t, "st-"+tc.name, cb.Query().Get("state"))
			// RFC 9207: success and error responses both carry iss.
			assert.Equal(t, h.server.URL, cb.Query().Get("iss"))
			if tc.wantCode {
				assert.NotEmpty(t, cb.Query().Get("code"))
				assert.Empty(t, cb.Query().Get("error"))
			} else {
				assert.Empty(t, cb.Query().Get("code"))
				assert.Equal(t, "access_denied", cb.Query().Get("error"))
				// Never leak the email address in the redirect error description.
				assert.NotContains(t, cb.RawQuery, "example.com")
			}
		})
	}
}

func TestGatewayPKCEFailureAndBadRedirectURI(t *testing.T) {
	t.Parallel()
	h := newTestGatewayHarness(t, "", []string{"alice@example.com"}, nil)
	redirectURI := "https://claude.ai/api/mcp/auth_callback"

	// Bad redirect URIs on Dynamic Client Registration are rejected.
	for _, badURI := range []string{
		"https://evil.example.com/callback",
		"http://claude.ai/api/mcp/auth_callback",
		"https://claude.ai/api/mcp/auth_callback#frag",
		"javascript:alert(1)",
	} {
		status, errBody := h.registerClient(t, map[string]any{"redirect_uris": []string{badURI}})
		assert.Equal(t, http.StatusBadRequest, status, "bad URI %q", badURI)
		assert.Equal(t, "invalid_redirect_uri", errBody["error"])
	}

	// Register valid client.
	status, reg := h.registerClient(t, map[string]any{"redirect_uris": []string{redirectURI}})
	require.Equal(t, http.StatusCreated, status)
	clientID := reg["client_id"].(string)

	// Unregistered redirect_uri on /oauth/authorize must return 400 (not 302).
	noRedirectClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	badAuthURL := h.server.URL + "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape("https://chatgpt.com/connector_platform_oauth_redirect") +
		"&code_challenge=" + pkceS256(strings.Repeat("x", 64)) + "&code_challenge_method=S256"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, badAuthURL, nil)
	require.NoError(t, err)
	resp, err := noRedirectClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// PKCE plain method rejected.
	plainAuthURL := h.server.URL + "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) +
		"&state=s1&code_challenge=" + strings.Repeat("x", 64) + "&code_challenge_method=plain"
	req, err = http.NewRequestWithContext(t.Context(), http.MethodGet, plainAuthURL, nil)
	require.NoError(t, err)
	resp, err = noRedirectClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusFound, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Location"), "error=invalid_request")

	// PKCE wrong verifier fails at /oauth/token and consumes the code.
	verifier := strings.Repeat("k", 64)
	cb := h.runAuthorizeFlow(t, clientID, redirectURI, "pkce-test", pkceS256(verifier), "mcp:read", "")
	authCode := cb.Query().Get("code")
	require.NotEmpty(t, authCode)

	badStatus, badErr := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {strings.Repeat("z", 64)},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, badStatus)
	assert.Equal(t, "invalid_grant", badErr["error"])

	// Subsequent attempt with the real verifier also fails because the code was consumed.
	retryStatus, retryErr := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, retryStatus)
	assert.Equal(t, "invalid_grant", retryErr["error"])

	// Mismatched redirect_uri at /oauth/token fails.
	cb2 := h.runAuthorizeFlow(t, clientID, redirectURI, "redir-mismatch", pkceS256(verifier), "mcp:read", "")
	authCode2 := cb2.Query().Get("code")
	require.NotEmpty(t, authCode2)
	misStatus, misErr := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {authCode2},
		"redirect_uri":  {"https://claude.com/api/mcp/auth_callback"},
		"code_verifier": {verifier},
	}, "", "")
	assert.Equal(t, http.StatusBadRequest, misStatus)
	assert.Equal(t, "invalid_grant", misErr["error"])
}

func TestGatewayHostProtectionAndNoOfflineAccessScope(t *testing.T) {
	t.Parallel()
	h := newTestGatewayHarness(t, "", []string{"alice@example.com"}, nil)

	// Spoofed Host header is rejected with 403 Forbidden (DNS rebinding guard).
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+"/.well-known/oauth-authorization-server", nil)
	require.NoError(t, err)
	req.Host = "evil.example.com"
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	// Without offline_access, no refresh_token is issued.
	redirectURI := "https://chatgpt.com/connector_platform_oauth_redirect"
	status, reg := h.registerClient(t, map[string]any{"redirect_uris": []string{redirectURI}})
	require.Equal(t, http.StatusCreated, status)
	clientID := reg["client_id"].(string)
	verifier := strings.Repeat("m", 64)
	cb := h.runAuthorizeFlow(t, clientID, redirectURI, "no-offline", pkceS256(verifier), "mcp:read", "")
	tokStatus, tok := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {cb.Query().Get("code")},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, "", "")
	require.Equal(t, http.StatusOK, tokStatus)
	assert.NotEmpty(t, tok["access_token"])
	assert.NotContains(t, tok, "refresh_token")
}

func TestGatewayConfidentialClientExpiredCodeAndCallbackCSRF(t *testing.T) {
	t.Parallel()
	h := newTestGatewayHarness(t, "", []string{"alice@example.com"}, nil)
	redirectURI := "https://claude.ai/api/mcp/auth_callback"

	// Register a confidential client using client_secret_basic.
	status, reg := h.registerClient(t, map[string]any{
		"client_name":                "Confidential Client",
		"redirect_uris":              []string{redirectURI},
		"token_endpoint_auth_method": "client_secret_basic",
	})
	require.Equal(t, http.StatusCreated, status)
	clientID := reg["client_id"].(string)
	clientSecret := reg["client_secret"].(string)
	require.NotEmpty(t, clientSecret)

	// Missing CSRF cookie on /oauth/callback must fail with 400.
	noCookieClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	verifier := strings.Repeat("c", 64)
	authReqURL := h.server.URL + "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(clientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) +
		"&code_challenge=" + pkceS256(verifier) + "&code_challenge_method=S256"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, authReqURL, nil)
	require.NoError(t, err)
	resp, err := noCookieClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusFound, resp.StatusCode)
	googleURL, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	// Follow Google authorize without carrying the gateway's CSRF cookie.
	gReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, googleURL.String(), nil)
	require.NoError(t, err)
	gResp, err := noCookieClient.Do(gReq)
	require.NoError(t, err)
	_ = gResp.Body.Close()
	require.Equal(t, http.StatusFound, gResp.StatusCode)
	cbReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, gResp.Header.Get("Location"), nil)
	require.NoError(t, err)
	cbResp, err := noCookieClient.Do(cbReq)
	require.NoError(t, err)
	_ = cbResp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, cbResp.StatusCode, "callback without CSRF cookie must be rejected")

	// Confidential client with wrong secret is rejected with 401.
	cb := h.runAuthorizeFlow(t, clientID, redirectURI, "conf-1", pkceS256(verifier), "mcp:read", "")
	authCode := cb.Query().Get("code")
	require.NotEmpty(t, authCode)
	badAuthStatus, badAuthBody := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, clientID, "wrong-secret")
	assert.Equal(t, http.StatusUnauthorized, badAuthStatus)
	assert.Equal(t, "invalid_client", badAuthBody["error"])

	// With the correct Basic Auth secret, exchange succeeds.
	okStatus, okTok := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {authCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, clientID, clientSecret)
	require.Equal(t, http.StatusOK, okStatus)
	assert.NotEmpty(t, okTok["access_token"])

	// Expired authorization code is rejected.
	cb2 := h.runAuthorizeFlow(t, clientID, redirectURI, "exp-code", pkceS256(verifier), "mcp:read", "")
	expiredCode := cb2.Query().Get("code")
	require.NotEmpty(t, expiredCode)
	h.advance(6 * time.Minute)
	expStatus, expBody := h.postToken(t, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {expiredCode},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}, clientID, clientSecret)
	assert.Equal(t, http.StatusBadRequest, expStatus)
	assert.Equal(t, "invalid_grant", expBody["error"])
}

func TestJSONRPCMethods(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`:                              "tools/list",
		`[{"jsonrpc":"2.0","method":"notifications/initialized"},{"id":2,"method":"tools/list"}]`: "notifications/initialized,tools/list",
		`{"jsonrpc":"2.0","id":1,"result":{}}`:                                                    "",
		`grant_type=authorization_code`:                                                           "",
	}
	for body, want := range cases {
		assert.Equal(t, want, jsonRPCMethods([]byte(body)), body)
	}
}

func TestParseP256JWK(t *testing.T) {
	t.Parallel()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	point, err := private.PublicKey.Bytes()
	require.NoError(t, err)

	// A coordinate can have redundant leading zero bytes.
	key, err := parseJWK(jwkKey{
		Kty: "EC", Crv: "P-256",
		X: base64.RawURLEncoding.EncodeToString(append([]byte{0}, point[1:33]...)),
		Y: base64.RawURLEncoding.EncodeToString(point[33:]),
	})
	require.NoError(t, err)
	public, ok := key.(*ecdsa.PublicKey)
	require.True(t, ok)
	assert.True(t, private.PublicKey.Equal(public))

	_, err = parseJWK(jwkKey{Kty: "EC", Crv: "P-256", X: "AQ", Y: "AQ"})
	require.ErrorContains(t, err, "EC point not on curve")
}
