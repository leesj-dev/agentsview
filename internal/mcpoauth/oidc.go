package mcpoauth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultGoogleIssuer is Google's OpenID Connect issuer URL.
	DefaultGoogleIssuer = "https://accounts.google.com"

	oidcCacheTTL      = 1 * time.Hour
	oidcClockSkew     = 60 * time.Second
	maxOIDCBodyBytes  = 1 << 20 // 1 MiB
	defaultHTTPClient = 15 * time.Second
)

type oidcDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

type jwkSet struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	// RSA fields
	N string `json:"n"`
	E string `json:"e"`
	// EC fields
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type verifiedIdentity struct {
	Email         string
	EmailVerified bool
	Subject       string
}

type oidcClient struct {
	issuer       string
	clientID     string
	clientSecret string
	httpClient   *http.Client
	now          func() time.Time

	mu              sync.Mutex
	discovery       *oidcDiscovery
	discoveryExpiry time.Time
	keys            map[string]crypto.PublicKey
	keysExpiry      time.Time
}

func newOIDCClient(issuer, clientID, clientSecret string, httpClient *http.Client, now func() time.Time) *oidcClient {
	if strings.TrimSpace(issuer) == "" {
		issuer = DefaultGoogleIssuer
	}
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPClient}
	}
	if now == nil {
		now = time.Now
	}
	return &oidcClient{
		issuer:       issuer,
		clientID:     clientID,
		clientSecret: clientSecret,
		httpClient:   httpClient,
		now:          now,
	}
}

func (c *oidcClient) discover(ctx context.Context) (*oidcDiscovery, error) {
	c.mu.Lock()
	if c.discovery != nil && c.now().Before(c.discoveryExpiry) {
		doc := *c.discovery
		c.mu.Unlock()
		return &doc, nil
	}
	c.mu.Unlock()

	discoveryURL := c.issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build OIDC discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch OIDC discovery: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC discovery returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read OIDC discovery: %w", err)
	}
	var doc oidcDiscovery
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode OIDC discovery: %w", err)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return nil, errors.New("OIDC discovery missing required endpoints")
	}

	c.mu.Lock()
	c.discovery = &doc
	c.discoveryExpiry = c.now().Add(oidcCacheTTL)
	c.mu.Unlock()
	return &doc, nil
}

func (c *oidcClient) authorizationURL(ctx context.Context, callbackURL, state, nonce, codeChallenge string) (string, error) {
	doc, err := c.discover(ctx)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(doc.AuthorizationEndpoint)
	if err != nil {
		return "", fmt.Errorf("parse OIDC authorization_endpoint: %w", err)
	}
	q := u.Query()
	q.Set("client_id", c.clientID)
	q.Set("redirect_uri", callbackURL)
	q.Set("response_type", "code")
	q.Set("scope", "openid email")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("prompt", "select_account")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *oidcClient) exchangeAndVerify(ctx context.Context, code, callbackURL, verifier, expectedNonce string) (*verifiedIdentity, error) {
	doc, err := c.discover(ctx)
	if err != nil {
		return nil, err
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {callbackURL},
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, doc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("build OIDC token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("exchange OIDC authorization code: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read OIDC token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC token endpoint returned HTTP %d", resp.StatusCode)
	}
	var tokenResp struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, fmt.Errorf("decode OIDC token response: %w", err)
	}
	if tokenResp.IDToken == "" {
		return nil, errors.New("OIDC token response missing id_token")
	}
	return c.verifyIDToken(ctx, doc.JWKSURI, tokenResp.IDToken, expectedNonce)
}

func (c *oidcClient) verifyIDToken(ctx context.Context, jwksURI, rawJWT, expectedNonce string) (*verifiedIdentity, error) {
	parts := strings.Split(rawJWT, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed ID token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid ID token header encoding")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid ID token payload encoding")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("invalid ID token signature encoding")
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, errors.New("invalid ID token header JSON")
	}
	if header.Alg != "RS256" && header.Alg != "ES256" {
		return nil, fmt.Errorf("unsupported ID token algorithm %q", header.Alg)
	}

	pubKey, err := c.lookupKey(ctx, jwksURI, header.Kid)
	if err != nil {
		return nil, err
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	if err := verifyJWTSignature(header.Alg, pubKey, signingInput, sigBytes); err != nil {
		return nil, err
	}

	var claims struct {
		Iss           string `json:"iss"`
		Sub           string `json:"sub"`
		Aud           any    `json:"aud"`
		Azp           string `json:"azp"`
		Exp           int64  `json:"exp"`
		Iat           int64  `json:"iat"`
		Nonce         string `json:"nonce"`
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("invalid ID token claims JSON")
	}

	if !c.issuerMatches(claims.Iss) {
		return nil, errors.New("ID token issuer mismatch")
	}
	if !audienceMatches(claims.Aud, claims.Azp, c.clientID) {
		return nil, errors.New("ID token audience mismatch")
	}

	now := c.now()
	if claims.Exp <= 0 || time.Unix(claims.Exp, 0).Add(oidcClockSkew).Before(now) {
		return nil, errors.New("ID token expired")
	}
	if claims.Iat > 0 && time.Unix(claims.Iat, 0).After(now.Add(oidcClockSkew)) {
		return nil, errors.New("ID token issued in the future")
	}
	if expectedNonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return nil, errors.New("ID token nonce mismatch")
	}

	// Require an explicit JSON boolean true for email_verified.
	verified, ok := claims.EmailVerified.(bool)
	if !ok {
		verified = false
	}

	return &verifiedIdentity{
		Email:         strings.ToLower(strings.TrimSpace(claims.Email)),
		EmailVerified: verified,
		Subject:       claims.Sub,
	}, nil
}

func (c *oidcClient) issuerMatches(iss string) bool {
	iss = strings.TrimRight(strings.TrimSpace(iss), "/")
	if iss == c.issuer {
		return true
	}
	// Per Google's OpenID Connect documentation, Google ID tokens may carry
	// either "https://accounts.google.com" or "accounts.google.com".
	return c.issuer == DefaultGoogleIssuer && iss == "accounts.google.com"
}

func audienceMatches(aud any, azp, clientID string) bool {
	switch v := aud.(type) {
	case string:
		return subtle.ConstantTimeCompare([]byte(v), []byte(clientID)) == 1
	case []any:
		found := false
		for _, item := range v {
			if s, ok := item.(string); ok && subtle.ConstantTimeCompare([]byte(s), []byte(clientID)) == 1 {
				found = true
				break
			}
		}
		if !found {
			return false
		}
		if len(v) > 1 {
			return subtle.ConstantTimeCompare([]byte(azp), []byte(clientID)) == 1
		}
		return true
	default:
		return false
	}
}

func (c *oidcClient) lookupKey(ctx context.Context, jwksURI, kid string) (crypto.PublicKey, error) {
	c.mu.Lock()
	if c.keys != nil && c.now().Before(c.keysExpiry) {
		if k, ok := selectJWK(c.keys, kid); ok {
			c.mu.Unlock()
			return k, nil
		}
	}
	c.mu.Unlock()

	keys, err := c.fetchJWKS(ctx, jwksURI)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.keys = keys
	c.keysExpiry = c.now().Add(oidcCacheTTL)
	c.mu.Unlock()

	if k, ok := selectJWK(keys, kid); ok {
		return k, nil
	}
	return nil, errors.New("no matching signing key found in OIDC JWKS")
}

func selectJWK(keys map[string]crypto.PublicKey, kid string) (crypto.PublicKey, bool) {
	if kid != "" {
		k, ok := keys[kid]
		return k, ok
	}
	if len(keys) == 1 {
		for _, k := range keys {
			return k, true
		}
	}
	return nil, false
}

func (c *oidcClient) fetchJWKS(ctx context.Context, jwksURI string) (map[string]crypto.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, fmt.Errorf("build JWKS request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read JWKS: %w", err)
	}
	var set jwkSet
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("decode JWKS: %w", err)
	}
	out := make(map[string]crypto.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		pub, err := parseJWK(k)
		if err != nil {
			continue
		}
		out[k.Kid] = pub
	}
	if len(out) == 0 {
		return nil, errors.New("OIDC JWKS contained no usable signing keys")
	}
	return out, nil
}

func parseJWK(k jwkKey) (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil || len(nBytes) == 0 {
			return nil, errors.New("invalid RSA modulus")
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
			return nil, errors.New("invalid RSA exponent")
		}
		var e int
		for _, b := range eBytes {
			e = (e << 8) | int(b)
		}
		if e < 3 {
			return nil, errors.New("invalid RSA exponent value")
		}
		n := new(big.Int).SetBytes(nBytes)
		if n.BitLen() < 2048 {
			return nil, errors.New("RSA key too small")
		}
		return &rsa.PublicKey{N: n, E: e}, nil
	case "EC":
		if k.Crv != "P-256" {
			return nil, errors.New("unsupported EC curve")
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, errors.New("invalid EC x coordinate")
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, errors.New("invalid EC y coordinate")
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		const coordinateSize = 32 // P-256 field width in bytes.
		if x.BitLen() > 8*coordinateSize || y.BitLen() > 8*coordinateSize {
			return nil, errors.New("EC point not on curve")
		}
		// Encode the unsigned coordinates as a fixed-width SEC 1 point.
		point := [1 + 2*coordinateSize]byte{4}
		x.FillBytes(point[1 : 1+coordinateSize])
		y.FillBytes(point[1+coordinateSize:])
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point[:])
		if err != nil {
			return nil, errors.New("EC point not on curve")
		}
		return pub, nil
	default:
		return nil, errors.New("unsupported JWK key type")
	}
}

func verifyJWTSignature(alg string, pub crypto.PublicKey, signingInput, sig []byte) error {
	digest := sha256.Sum256(signingInput)
	switch alg {
	case "RS256":
		rsaKey, ok := pub.(*rsa.PublicKey)
		if !ok {
			return errors.New("ID token RS256 signature requires RSA key")
		}
		if err := rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], sig); err != nil {
			return errors.New("invalid ID token RS256 signature")
		}
		return nil
	case "ES256":
		ecKey, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return errors.New("ID token ES256 signature requires EC key")
		}
		// JWS ES256 signature is R || S, each 32 bytes for P-256.
		if len(sig) != 64 {
			return errors.New("invalid ID token ES256 signature length")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(ecKey, digest[:], r, s) {
			return errors.New("invalid ID token ES256 signature")
		}
		return nil
	default:
		return fmt.Errorf("unsupported JWT algorithm %q", alg)
	}
}
