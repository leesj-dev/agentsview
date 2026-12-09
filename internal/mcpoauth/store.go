// Package mcpoauth implements an OAuth 2.0 authorization gateway for remote
// MCP clients (such as claude.ai and ChatGPT custom connectors) backed by
// Google OpenID Connect and an allowlist of verified email addresses.
package mcpoauth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const (
	// oauthApplicationID ("AVOA") identifies AgentsView MCP OAuth SQLite files
	// so OpenStore refuses to migrate an unrelated database file.
	oauthApplicationID = 0x41564F41

	currentSchemaVersion = 1

	defaultMaxClients = 256
)

var (
	ErrNotFound       = errors.New("oauth record not found")
	ErrInvalidGrant   = errors.New("invalid or expired grant")
	ErrTooManyClients = errors.New("registered client limit reached")
)

// Client is a dynamically registered OAuth 2.0 client.
type Client struct {
	ClientID                string
	ClientSecretHash        []byte // nil for public clients (auth method "none")
	ClientName              string
	RedirectURIs            []string
	GrantTypes              []string
	ResponseTypes           []string
	TokenEndpointAuthMethod string
	Scope                   string
	CreatedAt               time.Time
}

// AuthRequest is a short-lived pending upstream OIDC login transaction.
type AuthRequest struct {
	StateHash        []byte
	CookieHash       []byte
	ClientID         string
	RedirectURI      string
	ClientState      string
	CodeChallenge    string
	Scope            string
	Resource         string
	Nonce            string
	UpstreamVerifier string
	ExpiresAt        time.Time
}

// AuthCode is a short-lived single-use OAuth authorization code bound to PKCE.
type AuthCode struct {
	CodeHash      []byte
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	Scope         string
	Resource      string
	SubjectHash   []byte
	ExpiresAt     time.Time
}

// TokenRecord is a persisted hashed access or refresh token.
type TokenRecord struct {
	TokenHash   []byte
	TokenType   string // "access" or "refresh"
	ClientID    string
	SubjectHash []byte
	Scope       string
	Resource    string
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// Store persists registered OAuth clients, short-lived authorization state,
// and hashed access/refresh tokens in SQLite.
type Store struct {
	db *sql.DB
}

// hashSecret returns the SHA-256 digest of s. Raw tokens, codes, states, and
// secrets are never written to SQLite.
func hashSecret(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

// OpenStore opens or creates the SQLite OAuth store at path and runs any
// required non-destructive in-place schema migrations.
func OpenStore(ctx context.Context, path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve oauth store path: %w", err)
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create oauth store directory: %w", err)
	}

	// Ensure a newly created database file starts with 0600 permissions so
	// hashed client/token records stay private to the user.
	if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
		f, createErr := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if createErr != nil && !errors.Is(createErr, os.ErrExist) {
			return nil, fmt.Errorf("create oauth store file: %w", createErr)
		}
		if f != nil {
			_ = f.Close()
		}
	}

	db, err := sql.Open("sqlite3", sqliteDSN(abs))
	if err != nil {
		return nil, fmt.Errorf("open oauth store: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func sqliteDSN(absPath string) string {
	slash := filepath.ToSlash(absPath)
	if vol := filepath.VolumeName(absPath); len(vol) == 2 && vol[1] == ':' {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	q := url.Values{
		"mode":             {"rwc"},
		"_journal_mode":    {"WAL"},
		"_busy_timeout":    {"5000"},
		"_synchronous":     {"NORMAL"},
		"_foreign_keys":    {"ON"},
		"_stmt_cache_size": {"64"},
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

//nolint:kennlint // sqlcheck: Keep the shipped OAuth store constraint for existing databases.
const schemaV1DDL = `
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id                  TEXT PRIMARY KEY,
	client_secret_hash         BLOB,
	client_name                TEXT NOT NULL DEFAULT '',
	redirect_uris_json         TEXT NOT NULL,
	grant_types_json           TEXT NOT NULL,
	response_types_json        TEXT NOT NULL,
	token_endpoint_auth_method TEXT NOT NULL,
	scope                      TEXT NOT NULL DEFAULT '',
	created_at                 INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS oauth_auth_requests (
	state_hash        BLOB PRIMARY KEY,
	cookie_hash       BLOB NOT NULL,
	client_id         TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
	redirect_uri      TEXT NOT NULL,
	client_state      TEXT NOT NULL DEFAULT '',
	code_challenge    TEXT NOT NULL,
	scope             TEXT NOT NULL DEFAULT '',
	resource          TEXT NOT NULL DEFAULT '',
	nonce             TEXT NOT NULL,
	upstream_verifier TEXT NOT NULL,
	expires_at        INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oauth_auth_requests_expires ON oauth_auth_requests(expires_at);

CREATE TABLE IF NOT EXISTS oauth_auth_codes (
	code_hash      BLOB PRIMARY KEY,
	client_id      TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
	redirect_uri   TEXT NOT NULL,
	code_challenge TEXT NOT NULL,
	scope          TEXT NOT NULL DEFAULT '',
	resource       TEXT NOT NULL DEFAULT '',
	subject_hash   BLOB NOT NULL,
	expires_at     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oauth_auth_codes_expires ON oauth_auth_codes(expires_at);

CREATE TABLE IF NOT EXISTS oauth_tokens (
	token_hash   BLOB PRIMARY KEY,
	token_type   TEXT NOT NULL CHECK (token_type IN ('access', 'refresh')),
	client_id    TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
	subject_hash BLOB NOT NULL,
	scope        TEXT NOT NULL DEFAULT '',
	resource     TEXT NOT NULL DEFAULT '',
	expires_at   INTEGER NOT NULL,
	revoked_at   INTEGER,
	created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oauth_tokens_expires ON oauth_tokens(expires_at);
CREATE INDEX IF NOT EXISTS idx_oauth_tokens_client ON oauth_tokens(client_id);
`

func (s *Store) migrate(ctx context.Context) error {
	var appID, userVersion int
	if err := s.db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return fmt.Errorf("read oauth store application_id: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return fmt.Errorf("read oauth store user_version: %w", err)
	}
	if appID != 0 && appID != oauthApplicationID {
		return fmt.Errorf("oauth store file has unexpected SQLite application_id 0x%x", appID)
	}
	if userVersion > currentSchemaVersion {
		return fmt.Errorf("oauth store schema version %d is newer than supported version %d", userVersion, currentSchemaVersion)
	}
	if userVersion == currentSchemaVersion && appID == oauthApplicationID {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin oauth store migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if userVersion < 1 {
		if _, err := tx.ExecContext(ctx, schemaV1DDL); err != nil {
			return fmt.Errorf("apply oauth store schema v1: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", oauthApplicationID)); err != nil {
		return fmt.Errorf("set oauth store application_id: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
		return fmt.Errorf("set oauth store user_version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit oauth store migration: %w", err)
	}
	return nil
}

// RegisterClient persists a newly registered OAuth client, enforcing a cap on
// stored clients by pruning oldest clients with no active tokens if needed.
func (s *Store) RegisterClient(ctx context.Context, c Client, maxClients int, now time.Time) error {
	if maxClients <= 0 {
		maxClients = defaultMaxClients
	}
	redirectsJSON, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return err
	}
	grantsJSON, err := json.Marshal(c.GrantTypes)
	if err != nil {
		return err
	}
	responsesJSON, err := json.Marshal(c.ResponseTypes)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM oauth_clients").Scan(&count); err != nil {
		return err
	}
	if count >= maxClients {
		// Evict stale clients that hold no unexpired, unrevoked tokens.
		res, err := tx.ExecContext(ctx, `
			DELETE FROM oauth_clients
			WHERE client_id IN (
				SELECT oc.client_id
				FROM oauth_clients oc
				WHERE NOT EXISTS (
					SELECT 1 FROM oauth_tokens ot
					WHERE ot.client_id = oc.client_id
					  AND ot.revoked_at IS NULL
					  AND ot.expires_at > ?
				)
				ORDER BY oc.created_at ASC
				LIMIT ?
			)`, now.Unix(), count-maxClients+1)
		if err != nil {
			return err
		}
		removed, _ := res.RowsAffected()
		if count-int(removed) >= maxClients {
			return ErrTooManyClients
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO oauth_clients (
			client_id, client_secret_hash, client_name,
			redirect_uris_json, grant_types_json, response_types_json,
			token_endpoint_auth_method, scope, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ClientID, c.ClientSecretHash, c.ClientName,
		string(redirectsJSON), string(grantsJSON), string(responsesJSON),
		c.TokenEndpointAuthMethod, c.Scope, c.CreatedAt.Unix(),
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// GetClient retrieves a registered client by client_id.
func (s *Store) GetClient(ctx context.Context, clientID string) (*Client, error) {
	var c Client
	var redirectsJSON, grantsJSON, responsesJSON string
	var createdUnix int64
	err := s.db.QueryRowContext(ctx, `
		SELECT client_id, client_secret_hash, client_name,
		       redirect_uris_json, grant_types_json, response_types_json,
		       token_endpoint_auth_method, scope, created_at
		FROM oauth_clients
		WHERE client_id = ?`, clientID,
	).Scan(
		&c.ClientID, &c.ClientSecretHash, &c.ClientName,
		&redirectsJSON, &grantsJSON, &responsesJSON,
		&c.TokenEndpointAuthMethod, &c.Scope, &createdUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(redirectsJSON), &c.RedirectURIs); err != nil {
		return nil, fmt.Errorf("decode client redirect_uris: %w", err)
	}
	if err := json.Unmarshal([]byte(grantsJSON), &c.GrantTypes); err != nil {
		return nil, fmt.Errorf("decode client grant_types: %w", err)
	}
	if err := json.Unmarshal([]byte(responsesJSON), &c.ResponseTypes); err != nil {
		return nil, fmt.Errorf("decode client response_types: %w", err)
	}
	c.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return &c, nil
}

// SaveAuthRequest persists a pending upstream OIDC request and prunes expired rows.
func (s *Store) SaveAuthRequest(ctx context.Context, req AuthRequest, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_auth_requests WHERE expires_at <= ?", now.Unix()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO oauth_auth_requests (
			state_hash, cookie_hash, client_id, redirect_uri, client_state,
			code_challenge, scope, resource, nonce, upstream_verifier, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.StateHash, req.CookieHash, req.ClientID, req.RedirectURI, req.ClientState,
		req.CodeChallenge, req.Scope, req.Resource, req.Nonce, req.UpstreamVerifier,
		req.ExpiresAt.Unix(),
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ConsumeAuthRequest atomically retrieves and deletes a pending OIDC request.
func (s *Store) ConsumeAuthRequest(ctx context.Context, stateHash []byte, now time.Time) (*AuthRequest, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var req AuthRequest
	var expiresUnix int64
	err = tx.QueryRowContext(ctx, `
		SELECT state_hash, cookie_hash, client_id, redirect_uri, client_state,
		       code_challenge, scope, resource, nonce, upstream_verifier, expires_at
		FROM oauth_auth_requests
		WHERE state_hash = ?`, stateHash,
	).Scan(
		&req.StateHash, &req.CookieHash, &req.ClientID, &req.RedirectURI, &req.ClientState,
		&req.CodeChallenge, &req.Scope, &req.Resource, &req.Nonce, &req.UpstreamVerifier, &expiresUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_auth_requests WHERE state_hash = ?", stateHash); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	req.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	if !req.ExpiresAt.After(now) {
		return nil, ErrInvalidGrant
	}
	return &req, nil
}

// SaveAuthCode persists a single-use authorization code and prunes expired rows.
func (s *Store) SaveAuthCode(ctx context.Context, code AuthCode, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_auth_codes WHERE expires_at <= ?", now.Unix()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO oauth_auth_codes (
			code_hash, client_id, redirect_uri, code_challenge,
			scope, resource, subject_hash, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		code.CodeHash, code.ClientID, code.RedirectURI, code.CodeChallenge,
		code.Scope, code.Resource, code.SubjectHash, code.ExpiresAt.Unix(),
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ConsumeAuthCode atomically retrieves and deletes a single-use authorization code.
func (s *Store) ConsumeAuthCode(ctx context.Context, codeHash []byte, now time.Time) (*AuthCode, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var code AuthCode
	var expiresUnix int64
	err = tx.QueryRowContext(ctx, `
		SELECT code_hash, client_id, redirect_uri, code_challenge,
		       scope, resource, subject_hash, expires_at
		FROM oauth_auth_codes
		WHERE code_hash = ?`, codeHash,
	).Scan(
		&code.CodeHash, &code.ClientID, &code.RedirectURI, &code.CodeChallenge,
		&code.Scope, &code.Resource, &code.SubjectHash, &expiresUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_auth_codes WHERE code_hash = ?", codeHash); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	code.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	if !code.ExpiresAt.After(now) {
		return nil, ErrInvalidGrant
	}
	return &code, nil
}

// SaveTokens inserts one or more hashed token records atomically and prunes
// expired tokens.
func (s *Store) SaveTokens(ctx context.Context, tokens []TokenRecord, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_tokens WHERE expires_at <= ?", now.Unix()); err != nil {
		return err
	}
	for _, tok := range tokens {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO oauth_tokens (
				token_hash, token_type, client_id, subject_hash,
				scope, resource, expires_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			tok.TokenHash, tok.TokenType, tok.ClientID, tok.SubjectHash,
			tok.Scope, tok.Resource, tok.ExpiresAt.Unix(), tok.CreatedAt.Unix(),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LookupAccessToken returns the active access token record matching tokenHash.
func (s *Store) LookupAccessToken(ctx context.Context, tokenHash []byte, now time.Time) (*TokenRecord, error) {
	var tok TokenRecord
	var expiresUnix, createdUnix int64
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, token_type, client_id, subject_hash,
		       scope, resource, expires_at, created_at
		FROM oauth_tokens
		WHERE token_hash = ?
		  AND token_type = 'access'
		  AND revoked_at IS NULL
		  AND expires_at > ?`, tokenHash, now.Unix(),
	).Scan(
		&tok.TokenHash, &tok.TokenType, &tok.ClientID, &tok.SubjectHash,
		&tok.Scope, &tok.Resource, &expiresUnix, &createdUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	tok.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	tok.CreatedAt = time.Unix(createdUnix, 0).UTC()
	return &tok, nil
}

// RotateRefreshToken validates and revokes an active refresh token belonging to
// clientID, and persists the replacement access and refresh tokens in a single
// transaction.
func (s *Store) RotateRefreshToken(
	ctx context.Context,
	refreshHash []byte,
	clientID string,
	newAccess, newRefresh TokenRecord,
	now time.Time,
) (*TokenRecord, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var prev TokenRecord
	var expiresUnix, createdUnix int64
	var revokedUnix sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT token_hash, token_type, client_id, subject_hash,
		       scope, resource, expires_at, revoked_at, created_at
		FROM oauth_tokens
		WHERE token_hash = ? AND token_type = 'refresh'`, refreshHash,
	).Scan(
		&prev.TokenHash, &prev.TokenType, &prev.ClientID, &prev.SubjectHash,
		&prev.Scope, &prev.Resource, &expiresUnix, &revokedUnix, &createdUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	prev.ExpiresAt = time.Unix(expiresUnix, 0).UTC()
	prev.CreatedAt = time.Unix(createdUnix, 0).UTC()
	if revokedUnix.Valid || !prev.ExpiresAt.After(now) || prev.ClientID != clientID {
		return nil, ErrInvalidGrant
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE oauth_tokens
		SET revoked_at = ?
		WHERE token_hash = ? AND revoked_at IS NULL`, now.Unix(), refreshHash)
	if err != nil {
		return nil, err
	}
	if rows, _ := res.RowsAffected(); rows != 1 {
		return nil, ErrInvalidGrant
	}

	newAccess.SubjectHash = prev.SubjectHash
	newAccess.Scope = prev.Scope
	newAccess.Resource = prev.Resource
	newRefresh.SubjectHash = prev.SubjectHash
	newRefresh.Scope = prev.Scope
	newRefresh.Resource = prev.Resource

	for _, tok := range []TokenRecord{newAccess, newRefresh} {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO oauth_tokens (
				token_hash, token_type, client_id, subject_hash,
				scope, resource, expires_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			tok.TokenHash, tok.TokenType, tok.ClientID, tok.SubjectHash,
			tok.Scope, tok.Resource, tok.ExpiresAt.Unix(), tok.CreatedAt.Unix(),
		); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_tokens WHERE expires_at <= ?", now.Unix()); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &prev, nil
}
