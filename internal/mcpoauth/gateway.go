package mcpoauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/config"
)

const (
	defaultAccessTokenTTL  = 1 * time.Hour
	defaultRefreshTokenTTL = 30 * 24 * time.Hour
	defaultAuthCodeTTL     = 5 * time.Minute
	defaultAuthRequestTTL  = 10 * time.Minute

	maxOAuthBodyBytes = 64 << 10 // 64 KiB
	maxRedirectURIs   = 10
	oauthCookieName   = "agentsview_mcp_oauth"

	scopeMCPRead       = "mcp:read"
	scopeOfflineAccess = "offline_access"
)

// Options configures an OAuth 2.0 gateway for remote MCP clients.
type Options struct {
	PublicURL           string
	GoogleClientID      string
	GoogleClientSecret  string
	AllowedEmails       []string
	AllowedRedirectURIs []string
	Store               *Store
	OIDCIssuer          string
	HTTPClient          *http.Client
	Now                 func() time.Time

	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	AuthCodeTTL     time.Duration
	AuthRequestTTL  time.Duration
	MaxClients      int
}

// Gateway serves the MCP OAuth 2.0 metadata, Dynamic Client Registration,
// Google OIDC authorization delegation, and token endpoints, and validates
// issued access tokens on the protected MCP handler.
type Gateway struct {
	publicURL           string
	origin              string
	basePath            string
	publicHostname      string
	publicPort          string
	isHTTPS             bool
	allowedEmails       map[string]struct{}
	allowedRedirectURIs map[string]struct{}
	store               *Store
	oidc                *oidcClient
	now                 func() time.Time

	accessTokenTTL  time.Duration
	refreshTokenTTL time.Duration
	authCodeTTL     time.Duration
	authRequestTTL  time.Duration
	maxClients      int
}

// New validates opts and builds a ready-to-serve OAuth Gateway.
func New(opts Options) (*Gateway, error) {
	publicURL := strings.TrimRight(strings.TrimSpace(opts.PublicURL), "/")
	if publicURL == "" {
		return nil, errors.New("mcpoauth: public_url is required")
	}
	parsedURL, err := url.Parse(publicURL)
	if err != nil || parsedURL.Host == "" {
		return nil, errors.New("mcpoauth: invalid public_url")
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	if scheme != "https" && (scheme != "http" || !isLoopbackHostname(parsedURL.Hostname())) {
		return nil, errors.New("mcpoauth: public_url must use https (or http on loopback)")
	}
	if opts.Store == nil {
		return nil, errors.New("mcpoauth: store is required")
	}
	clientID := strings.TrimSpace(opts.GoogleClientID)
	clientSecret := strings.TrimSpace(opts.GoogleClientSecret)
	if clientID == "" || clientSecret == "" {
		return nil, errors.New("mcpoauth: google_client_id and google_client_secret are required")
	}

	allowedEmails := make(map[string]struct{}, len(opts.AllowedEmails))
	for _, raw := range opts.AllowedEmails {
		e := strings.ToLower(strings.TrimSpace(raw))
		if e != "" {
			allowedEmails[e] = struct{}{}
		}
	}
	if len(allowedEmails) == 0 {
		return nil, errors.New("mcpoauth: at least one allowed email is required")
	}

	redirectList := opts.AllowedRedirectURIs
	if len(redirectList) == 0 {
		redirectList = config.DefaultMCPOAuthRedirectURIs
	}
	allowedRedirects := make(map[string]struct{}, len(redirectList))
	for _, raw := range redirectList {
		if err := config.ValidateMCPOAuthRedirectURI(raw); err != nil {
			return nil, fmt.Errorf("mcpoauth: allowed redirect URI: %w", err)
		}
		allowedRedirects[raw] = struct{}{}
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}
	accessTTL := opts.AccessTokenTTL
	if accessTTL <= 0 {
		accessTTL = defaultAccessTokenTTL
	}
	refreshTTL := opts.RefreshTokenTTL
	if refreshTTL <= 0 {
		refreshTTL = defaultRefreshTokenTTL
	}
	codeTTL := opts.AuthCodeTTL
	if codeTTL <= 0 {
		codeTTL = defaultAuthCodeTTL
	}
	reqTTL := opts.AuthRequestTTL
	if reqTTL <= 0 {
		reqTTL = defaultAuthRequestTTL
	}
	maxClients := opts.MaxClients
	if maxClients <= 0 {
		maxClients = defaultMaxClients
	}

	port := parsedURL.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}

	basePath := strings.TrimRight(parsedURL.Path, "/")
	if basePath == "/" {
		basePath = ""
	}
	origin := scheme + "://" + parsedURL.Host

	return &Gateway{
		publicURL:           publicURL,
		origin:              origin,
		basePath:            basePath,
		publicHostname:      strings.ToLower(parsedURL.Hostname()),
		publicPort:          port,
		isHTTPS:             scheme == "https",
		allowedEmails:       allowedEmails,
		allowedRedirectURIs: allowedRedirects,
		store:               opts.Store,
		oidc:                newOIDCClient(opts.OIDCIssuer, clientID, clientSecret, opts.HTTPClient, now),
		now:                 now,
		accessTokenTTL:      accessTTL,
		refreshTokenTTL:     refreshTTL,
		authCodeTTL:         codeTTL,
		authRequestTTL:      reqTTL,
		maxClients:          maxClients,
	}, nil
}

// Handler wraps mcpHandler with the OAuth 2.0 metadata, registration,
// authorization, callback, and token routes, plus Bearer authentication that
// accepts issued OAuth access tokens alongside staticBearerToken (if non-empty).
// Host-header validation allows loopback hosts and the configured public_url
// host while rejecting unknown hosts (preserving DNS-rebinding protection).
//
//nolint:kennlint // nohttpmux: OAuth discovery and MCP are served on a separate protocol listener.
func (g *Gateway) Handler(mcpHandler http.Handler, staticBearerToken string) http.Handler {
	mux := http.NewServeMux()
	// Register RFC 9728 / RFC 8414 path-inserted well-known routes (when basePath is set)
	// as well as root/prefix routes so both stripping and pass-through reverse proxies work.
	for _, path := range uniquePaths([]string{
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource" + g.basePath,
		g.basePath + "/.well-known/oauth-protected-resource",
	}) {
		mux.HandleFunc("GET "+path, g.handleProtectedResourceRoot)
	}
	for _, path := range uniquePaths([]string{
		"/.well-known/oauth-protected-resource/mcp",
		"/.well-known/oauth-protected-resource" + g.basePath + "/mcp",
		g.basePath + "/.well-known/oauth-protected-resource/mcp",
	}) {
		mux.HandleFunc("GET "+path, g.handleProtectedResourceMCP)
	}
	// Some connectors probe discovery aliases directly.
	for _, path := range uniquePaths([]string{
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/mcp",
		"/.well-known/oauth-authorization-server" + g.basePath,
		"/.well-known/oauth-authorization-server" + g.basePath + "/mcp",
		g.basePath + "/.well-known/oauth-authorization-server",
		g.basePath + "/.well-known/oauth-authorization-server/mcp",
		"/.well-known/openid-configuration",
		"/.well-known/openid-configuration/mcp",
		"/.well-known/openid-configuration" + g.basePath,
		"/.well-known/openid-configuration" + g.basePath + "/mcp",
		g.basePath + "/.well-known/openid-configuration",
		g.basePath + "/.well-known/openid-configuration/mcp",
	}) {
		mux.HandleFunc("GET "+path, g.handleAuthServerMetadata)
	}
	for _, pfx := range uniquePaths([]string{"", g.basePath}) {
		mux.HandleFunc("POST "+pfx+"/oauth/register", g.handleRegister)
		mux.HandleFunc("GET "+pfx+"/oauth/authorize", g.handleAuthorize)
		mux.HandleFunc("GET "+pfx+"/oauth/callback", g.handleCallback)
		mux.HandleFunc("POST "+pfx+"/oauth/token", g.handleToken)
	}

	protectedMCP := g.withAuth(mcpHandler, staticBearerToken)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p != "/" && p != "/mcp" && (g.basePath == "" || (p != g.basePath && p != g.basePath+"/" && p != g.basePath+"/mcp")) {
			http.NotFound(w, r)
			return
		}
		protectedMCP.ServeHTTP(w, r)
	})

	return withRequestLog(g.withAllowedHost(mux))
}

func uniquePaths(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// statusRecorder captures the response status for withRequestLog.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// withRequestLog logs one line per request so connector setup failures can
// be traced to the path a client asked for. It records the method, path,
// status, User-Agent, the MCP protocol version header, and for POST bodies
// only the JSON-RPC method names: never the query string (OAuth codes and
// state), request arguments, or any header value that may carry a token.
func withRequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rpc := ""
		if r.Method == http.MethodPost && r.Body != nil {
			head, err := io.ReadAll(io.LimitReader(r.Body, maxLoggedRPCBodyBytes))
			if err == nil {
				rpc = jsonRPCMethods(head)
			}
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("mcp http: %s %s -> %d rpc=%q proto=%q ua=%q",
			r.Method, r.URL.Path, rec.status, rpc,
			r.Header.Get("Mcp-Protocol-Version"), r.UserAgent())
	})
}

// maxLoggedRPCBodyBytes bounds how much of a POST body withRequestLog reads
// to find JSON-RPC method names; the rest streams through unread.
const maxLoggedRPCBodyBytes = 64 << 10

// jsonRPCMethods returns the comma-separated JSON-RPC method names in body
// (a single message or a batch), or "" when body is not JSON-RPC.
func jsonRPCMethods(body []byte) string {
	type message struct {
		Method string `json:"method"`
	}
	var one message
	if err := json.Unmarshal(body, &one); err == nil {
		return one.Method
	}
	var batch []message
	if err := json.Unmarshal(body, &batch); err != nil {
		return ""
	}
	names := make([]string, 0, len(batch))
	for _, m := range batch {
		names = append(names, m.Method)
	}
	return strings.Join(names, ",")
}

// ValidateAccessToken validates an opaque bearer token against the OAuth store.
func (g *Gateway) ValidateAccessToken(ctx context.Context, rawToken, requestResource string) (*TokenRecord, error) {
	if rawToken == "" {
		return nil, ErrNotFound
	}
	tok, err := g.store.LookupAccessToken(ctx, hashSecret(rawToken), g.now())
	if err != nil {
		return nil, err
	}
	if tok.Resource != "" && tok.Resource != g.publicURL && tok.Resource != requestResource {
		return nil, ErrNotFound
	}
	return tok, nil
}

func (g *Gateway) withAllowedHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.isAllowedHost(r.Host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *Gateway) isAllowedHost(rawHost string) bool {
	if rawHost == "" {
		return false
	}
	host, port := splitHostOptionalPort(rawHost)
	host = strings.ToLower(host)
	if isLoopbackHostname(host) {
		return true
	}
	if host != g.publicHostname {
		return false
	}
	if port == "" {
		return (g.isHTTPS && g.publicPort == "443") || (!g.isHTTPS && g.publicPort == "80")
	}
	return port == g.publicPort
}

func splitHostOptionalPort(hostport string) (host, port string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return h, p
	}
	// Bare IPv6 literal in brackets like "[::1]"
	if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		return hostport[1 : len(hostport)-1], ""
	}
	return hostport, ""
}

func isLoopbackHostname(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g *Gateway) withAuth(next http.Handler, staticBearerToken string) http.Handler {
	staticBytes := []byte(staticBearerToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, hasBearer := parseBearerHeader(r.Header.Get("Authorization"))
		if hasBearer {
			if len(staticBytes) > 0 && subtle.ConstantTimeCompare([]byte(token), staticBytes) == 1 {
				next.ServeHTTP(w, r)
				return
			}
			reqResource := g.resourceForPath(r.URL.Path)
			if _, err := g.ValidateAccessToken(r.Context(), token, reqResource); err == nil {
				next.ServeHTTP(w, r)
				return
			}
		}

		metadataURL := g.origin + "/.well-known/oauth-protected-resource" + g.basePath
		if r.URL.Path == "/mcp" || (g.basePath != "" && r.URL.Path == g.basePath+"/mcp") {
			metadataURL += "/mcp"
		}
		challenge := fmt.Sprintf(`Bearer resource_metadata="%s", scope="%s"`, metadataURL, scopeMCPRead)
		if hasBearer {
			challenge += `, error="invalid_token"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
}

func parseBearerHeader(header string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func (g *Gateway) resourceForPath(path string) string {
	if path == "/mcp" || (g.basePath != "" && path == g.basePath+"/mcp") {
		return g.publicURL + "/mcp"
	}
	return g.publicURL
}

func (g *Gateway) handleProtectedResourceRoot(w http.ResponseWriter, _ *http.Request) {
	g.writeProtectedResourceMetadata(w, g.publicURL)
}

func (g *Gateway) handleProtectedResourceMCP(w http.ResponseWriter, _ *http.Request) {
	g.writeProtectedResourceMetadata(w, g.publicURL+"/mcp")
}

func (g *Gateway) writeProtectedResourceMetadata(w http.ResponseWriter, resource string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 resource,
		"authorization_servers":    []string{g.publicURL},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{scopeMCPRead, scopeOfflineAccess},
	})
}

func (g *Gateway) handleAuthServerMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                g.publicURL,
		"authorization_endpoint":                g.publicURL + "/oauth/authorize",
		"token_endpoint":                        g.publicURL + "/oauth/token",
		"registration_endpoint":                 g.publicURL + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post", "client_secret_basic"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      []string{scopeMCPRead, scopeOfflineAccess},
		// RFC 9207: every authorization response carries iss. ChatGPT only
		// uses its fixed connector_platform_oauth_redirect callback (which
		// the default redirect allowlist contains) for servers that
		// advertise this; otherwise it registers a per-connection callback.
		"authorization_response_iss_parameter_supported": true,
	})
}

type registerRequest struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	Scope                   string   `json:"scope"`
}

func (g *Gateway) handleRegister(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	body, err := io.ReadAll(io.LimitReader(r.Body, maxOAuthBodyBytes+1))
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "failed to read request body")
		return
	}
	if len(body) > maxOAuthBodyBytes {
		writeOAuthError(w, http.StatusRequestEntityTooLarge, "invalid_client_metadata", "request body too large")
		return
	}
	var req registerRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "invalid JSON payload")
		return
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > maxRedirectURIs {
		writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must contain 1 to 10 URIs")
		return
	}
	redirects := make([]string, 0, len(req.RedirectURIs))
	for _, rawURI := range req.RedirectURIs {
		if err := config.ValidateMCPOAuthRedirectURI(rawURI); err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
			return
		}
		if _, ok := g.allowedRedirectURIs[rawURI]; !ok {
			writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri is not in the server allowlist")
			return
		}
		if !slices.Contains(redirects, rawURI) {
			redirects = append(redirects, rawURI)
		}
	}

	grantTypes := req.GrantTypes
	if len(grantTypes) == 0 {
		grantTypes = []string{"authorization_code", "refresh_token"}
	}
	for _, gt := range grantTypes {
		if gt != "authorization_code" && gt != "refresh_token" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "unsupported grant_type")
			return
		}
	}
	if !slices.Contains(grantTypes, "authorization_code") {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "grant_types must include authorization_code")
		return
	}

	responseTypes := req.ResponseTypes
	if len(responseTypes) == 0 {
		responseTypes = []string{"code"}
	}
	for _, rt := range responseTypes {
		if rt != "code" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "unsupported response_type")
			return
		}
	}

	authMethod := req.TokenEndpointAuthMethod
	if authMethod == "" {
		authMethod = "none"
	}
	switch authMethod {
	case "none", "client_secret_post", "client_secret_basic":
	default:
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "unsupported token_endpoint_auth_method")
		return
	}

	clientID, err := randomToken("av_client_")
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to generate client_id")
		return
	}

	var plainSecret string
	var secretHash []byte
	if authMethod != "none" {
		plainSecret, err = randomToken("av_cs_")
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to generate client_secret")
			return
		}
		secretHash = hashSecret(plainSecret)
	}

	now := g.now().UTC()
	client := Client{
		ClientID:                clientID,
		ClientSecretHash:        secretHash,
		ClientName:              strings.TrimSpace(req.ClientName),
		RedirectURIs:            redirects,
		GrantTypes:              grantTypes,
		ResponseTypes:           responseTypes,
		TokenEndpointAuthMethod: authMethod,
		Scope:                   normalizeScope(req.Scope),
		CreatedAt:               now,
	}
	if err := g.store.RegisterClient(r.Context(), client, g.maxClients, now); err != nil {
		if errors.Is(err, ErrTooManyClients) {
			writeOAuthError(w, http.StatusTooManyRequests, "invalid_client_metadata", "registered client limit reached")
			return
		}
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to persist client registration")
		return
	}

	resp := map[string]any{
		"client_id":                  client.ClientID,
		"client_id_issued_at":        now.Unix(),
		"redirect_uris":              client.RedirectURIs,
		"grant_types":                client.GrantTypes,
		"response_types":             client.ResponseTypes,
		"token_endpoint_auth_method": client.TokenEndpointAuthMethod,
	}
	if client.ClientName != "" {
		resp["client_name"] = client.ClientName
	}
	if client.Scope != "" {
		resp["scope"] = client.Scope
	}
	if plainSecret != "" {
		resp["client_secret"] = plainSecret
		resp["client_secret_expires_at"] = 0
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (g *Gateway) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	q := r.URL.Query()
	clientID := q.Get("client_id")
	redirectURI := q.Get("redirect_uri")
	clientState := q.Get("state")

	// Per RFC 6749 §4.1.2.1, never redirect when client_id or redirect_uri
	// cannot be verified.
	if clientID == "" || redirectURI == "" {
		http.Error(w, "invalid request: client_id and redirect_uri are required", http.StatusBadRequest)
		return
	}
	client, err := g.store.GetClient(r.Context(), clientID)
	if err != nil {
		http.Error(w, "invalid client_id", http.StatusBadRequest)
		return
	}
	if !slices.Contains(client.RedirectURIs, redirectURI) {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	if _, ok := g.allowedRedirectURIs[redirectURI]; !ok {
		http.Error(w, "redirect_uri is not allowed", http.StatusBadRequest)
		return
	}

	if q.Get("response_type") != "code" {
		g.redirectOAuthError(w, r, redirectURI, clientState, "unsupported_response_type", "only response_type=code is supported")
		return
	}
	codeChallenge := q.Get("code_challenge")
	codeChallengeMethod := q.Get("code_challenge_method")
	if codeChallengeMethod != "S256" || len(codeChallenge) < 43 || len(codeChallenge) > 128 {
		g.redirectOAuthError(w, r, redirectURI, clientState, "invalid_request", "PKCE S256 code_challenge is required")
		return
	}

	resource, err := g.validateResourceParam(q.Get("resource"))
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "invalid_target", "requested resource is not served by this gateway")
		return
	}

	scope := normalizeScope(q.Get("scope"))

	upstreamState, err := randomToken("")
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "failed to initialize authorization")
		return
	}
	cookieVal, err := randomToken("")
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "failed to initialize authorization")
		return
	}
	nonce, err := randomToken("")
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "failed to initialize authorization")
		return
	}
	upstreamVerifier, err := randomToken("")
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "failed to initialize authorization")
		return
	}
	upstreamChallenge := pkceS256(upstreamVerifier)

	callbackURL := g.publicURL + "/oauth/callback"
	googleAuthURL, err := g.oidc.authorizationURL(r.Context(), callbackURL, upstreamState, nonce, upstreamChallenge)
	if err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "upstream identity provider unavailable")
		return
	}

	now := g.now().UTC()
	authReq := AuthRequest{
		StateHash:        hashSecret(upstreamState),
		CookieHash:       hashSecret(cookieVal),
		ClientID:         client.ClientID,
		RedirectURI:      redirectURI,
		ClientState:      clientState,
		CodeChallenge:    codeChallenge,
		Scope:            scope,
		Resource:         resource,
		Nonce:            nonce,
		UpstreamVerifier: upstreamVerifier,
		ExpiresAt:        now.Add(g.authRequestTTL),
	}
	if err := g.store.SaveAuthRequest(r.Context(), authReq, now); err != nil {
		g.redirectOAuthError(w, r, redirectURI, clientState, "server_error", "failed to persist authorization request")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookieName,
		Value:    cookieVal,
		Path:     g.basePath + "/oauth/callback",
		MaxAge:   int(g.authRequestTTL.Seconds()),
		HttpOnly: true,
		Secure:   g.isHTTPS,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, googleAuthURL, http.StatusFound)
}

func (g *Gateway) handleCallback(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	q := r.URL.Query()
	state := q.Get("state")
	if state == "" {
		http.Error(w, "missing state parameter", http.StatusBadRequest)
		return
	}

	// Always clear the short-lived CSRF cookie on callback.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookieName,
		Value:    "",
		Path:     g.basePath + "/oauth/callback",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   g.isHTTPS,
		SameSite: http.SameSiteLaxMode,
	})

	now := g.now().UTC()
	authReq, err := g.store.ConsumeAuthRequest(r.Context(), hashSecret(state), now)
	if err != nil {
		http.Error(w, "invalid or expired authorization session", http.StatusBadRequest)
		return
	}

	cookie, err := r.Cookie(oauthCookieName)
	if err != nil || subtle.ConstantTimeCompare(hashSecret(cookie.Value), authReq.CookieHash) != 1 {
		http.Error(w, "invalid authorization session cookie", http.StatusBadRequest)
		return
	}

	if upstreamErr := q.Get("error"); upstreamErr != "" {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "access_denied", "upstream authentication was denied")
		return
	}
	upstreamCode := q.Get("code")
	if upstreamCode == "" {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "access_denied", "missing upstream authorization code")
		return
	}

	callbackURL := g.publicURL + "/oauth/callback"
	identity, err := g.oidc.exchangeAndVerify(r.Context(), upstreamCode, callbackURL, authReq.UpstreamVerifier, authReq.Nonce)
	if err != nil {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "access_denied", "identity verification failed")
		return
	}

	if !identity.EmailVerified || !g.isEmailAllowed(identity.Email) {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "access_denied", "account not authorized")
		return
	}

	authCode, err := randomToken("av_code_")
	if err != nil {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "server_error", "failed to issue authorization code")
		return
	}

	rec := AuthCode{
		CodeHash:      hashSecret(authCode),
		ClientID:      authReq.ClientID,
		RedirectURI:   authReq.RedirectURI,
		CodeChallenge: authReq.CodeChallenge,
		Scope:         authReq.Scope,
		Resource:      authReq.Resource,
		SubjectHash:   hashSecret(identity.Email),
		ExpiresAt:     now.Add(g.authCodeTTL),
	}
	if err := g.store.SaveAuthCode(r.Context(), rec, now); err != nil {
		g.redirectOAuthError(w, r, authReq.RedirectURI, authReq.ClientState, "server_error", "failed to save authorization code")
		return
	}

	dest, err := url.Parse(authReq.RedirectURI)
	if err != nil {
		http.Error(w, "invalid redirect_uri", http.StatusInternalServerError)
		return
	}
	dq := dest.Query()
	dq.Set("code", authCode)
	if authReq.ClientState != "" {
		dq.Set("state", authReq.ClientState)
	}
	dq.Set("iss", g.publicURL)
	dest.RawQuery = dq.Encode()
	http.Redirect(w, r, dest.String(), http.StatusFound)
}

func (g *Gateway) handleToken(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxOAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}

	client, ok := g.authenticateTokenClient(r)
	if !ok {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return
	}

	grantType := r.PostForm.Get("grant_type")
	switch grantType {
	case "authorization_code":
		g.handleAuthorizationCodeGrant(w, r, client)
	case "refresh_token":
		g.handleRefreshTokenGrant(w, r, client)
	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "supported grant types are authorization_code and refresh_token")
	}
}

func (g *Gateway) authenticateTokenClient(r *http.Request) (*Client, bool) {
	basicID, basicSecret, hasBasic := r.BasicAuth()
	formID := r.PostForm.Get("client_id")
	formSecret := r.PostForm.Get("client_secret")

	clientID := formID
	if hasBasic {
		if formID != "" && formID != basicID {
			return nil, false
		}
		clientID = basicID
	}
	if clientID == "" {
		return nil, false
	}

	client, err := g.store.GetClient(r.Context(), clientID)
	if err != nil {
		return nil, false
	}

	switch client.TokenEndpointAuthMethod {
	case "none":
		if hasBasic || formSecret != "" {
			return nil, false
		}
		return client, true
	case "client_secret_basic":
		if !hasBasic || subtle.ConstantTimeCompare(hashSecret(basicSecret), client.ClientSecretHash) != 1 {
			return nil, false
		}
		return client, true
	case "client_secret_post":
		if formSecret == "" || subtle.ConstantTimeCompare(hashSecret(formSecret), client.ClientSecretHash) != 1 {
			return nil, false
		}
		return client, true
	default:
		return nil, false
	}
}

func (g *Gateway) handleAuthorizationCodeGrant(w http.ResponseWriter, r *http.Request, client *Client) {
	code := r.PostForm.Get("code")
	redirectURI := r.PostForm.Get("redirect_uri")
	verifier := r.PostForm.Get("code_verifier")
	if code == "" || redirectURI == "" || verifier == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "code, redirect_uri, and code_verifier are required")
		return
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "invalid PKCE code_verifier")
		return
	}

	now := g.now().UTC()
	rec, err := g.store.ConsumeAuthCode(r.Context(), hashSecret(code), now)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid or expired")
		return
	}
	if rec.ClientID != client.ClientID || rec.RedirectURI != redirectURI {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "authorization code binding mismatch")
		return
	}
	if subtle.ConstantTimeCompare([]byte(pkceS256(verifier)), []byte(rec.CodeChallenge)) != 1 {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}

	resource := rec.Resource
	if reqRes := r.PostForm.Get("resource"); reqRes != "" {
		validated, err := g.validateResourceParam(reqRes)
		if err != nil || (resource != "" && validated != resource) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_target", "resource parameter mismatch")
			return
		}
		resource = validated
	}

	accessToken, err := randomToken("av_at_")
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to mint access token")
		return
	}
	tokens := []TokenRecord{{
		TokenHash:   hashSecret(accessToken),
		TokenType:   "access",
		ClientID:    client.ClientID,
		SubjectHash: rec.SubjectHash,
		Scope:       rec.Scope,
		Resource:    resource,
		ExpiresAt:   now.Add(g.accessTokenTTL),
		CreatedAt:   now,
	}}

	var refreshToken string
	if hasScope(rec.Scope, scopeOfflineAccess) && slices.Contains(client.GrantTypes, "refresh_token") {
		refreshToken, err = randomToken("av_rt_")
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to mint refresh token")
			return
		}
		tokens = append(tokens, TokenRecord{
			TokenHash:   hashSecret(refreshToken),
			TokenType:   "refresh",
			ClientID:    client.ClientID,
			SubjectHash: rec.SubjectHash,
			Scope:       rec.Scope,
			Resource:    resource,
			ExpiresAt:   now.Add(g.refreshTokenTTL),
			CreatedAt:   now,
		})
	}

	if err := g.store.SaveTokens(r.Context(), tokens, now); err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to persist issued tokens")
		return
	}

	g.writeTokenResponse(w, accessToken, refreshToken, rec.Scope)
}

func (g *Gateway) handleRefreshTokenGrant(w http.ResponseWriter, r *http.Request, client *Client) {
	if !slices.Contains(client.GrantTypes, "refresh_token") {
		writeOAuthError(w, http.StatusBadRequest, "unauthorized_client", "client is not authorized for refresh_token grant")
		return
	}
	oldRefresh := r.PostForm.Get("refresh_token")
	if oldRefresh == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}

	newAccess, err := randomToken("av_at_")
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to mint access token")
		return
	}
	newRefresh, err := randomToken("av_rt_")
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to mint refresh token")
		return
	}

	now := g.now().UTC()
	prev, err := g.store.RotateRefreshToken(
		r.Context(),
		hashSecret(oldRefresh),
		client.ClientID,
		TokenRecord{
			TokenHash: hashSecret(newAccess),
			TokenType: "access",
			ClientID:  client.ClientID,
			ExpiresAt: now.Add(g.accessTokenTTL),
			CreatedAt: now,
		},
		TokenRecord{
			TokenHash: hashSecret(newRefresh),
			TokenType: "refresh",
			ClientID:  client.ClientID,
			ExpiresAt: now.Add(g.refreshTokenTTL),
			CreatedAt: now,
		},
		now,
	)
	if err != nil {
		if errors.Is(err, ErrInvalidGrant) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid, expired, or revoked")
			return
		}
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "failed to rotate refresh token")
		return
	}

	g.writeTokenResponse(w, newAccess, newRefresh, prev.Scope)
}

func (g *Gateway) writeTokenResponse(w http.ResponseWriter, accessToken, refreshToken, scope string) {
	response := struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
		RefreshToken string `json:"refresh_token,omitempty"`
	}{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(g.accessTokenTTL.Seconds()),
		Scope:        scope,
		RefreshToken: refreshToken,
	}
	writeJSON(w, http.StatusOK, response)
}

func (g *Gateway) isEmailAllowed(email string) bool {
	if email == "" {
		return false
	}
	_, ok := g.allowedEmails[strings.ToLower(strings.TrimSpace(email))]
	return ok
}

func (g *Gateway) validateResourceParam(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil
	}
	if trimmed == g.publicURL || trimmed == g.publicURL+"/mcp" {
		return trimmed, nil
	}
	return "", errors.New("resource does not match server")
}

func normalizeScope(raw string) string {
	offline := false
	for tok := range strings.FieldsSeq(raw) {
		if tok == scopeOfflineAccess {
			offline = true
		}
	}
	if offline {
		return scopeMCPRead + " " + scopeOfflineAccess
	}
	return scopeMCPRead
}

func hasScope(scope, target string) bool {
	return slices.Contains(strings.Fields(scope), target)
}

func pkceS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomToken(prefix string) (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func setNoStoreHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, payload)
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{
		"error":             code,
		"error_description": description,
	})
}

// redirectOAuthError sends an authorization error response to the client's
// redirect URI. Like the success response it carries iss (RFC 9207), which
// the metadata advertises through authorization_response_iss_parameter_supported.
func (g *Gateway) redirectOAuthError(w http.ResponseWriter, r *http.Request, redirectURI, state, code, description string) {
	dest, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, code, http.StatusBadRequest)
		return
	}
	q := dest.Query()
	q.Set("error", code)
	if description != "" {
		q.Set("error_description", description)
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", g.publicURL)
	dest.RawQuery = q.Encode()
	http.Redirect(w, r, dest.String(), http.StatusFound)
}
