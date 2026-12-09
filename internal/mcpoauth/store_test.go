package mcpoauth

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreOpenMigrateAndReopenPreservesData(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "mcp", "oauth.db")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	store, err := OpenStore(ctx, dbPath)
	require.NoError(t, err)

	rawSecret := "super-secret-client-credential"
	rawAccess := "av_at_raw_access_token_value"
	rawEmail := "alice@example.com"

	require.NoError(t, store.RegisterClient(ctx, Client{
		ClientID:                "av_client_1",
		ClientSecretHash:        hashSecret(rawSecret),
		ClientName:              "Test Connector",
		RedirectURIs:            []string{"https://claude.ai/api/mcp/auth_callback"},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "client_secret_post",
		Scope:                   "mcp:read offline_access",
		CreatedAt:               now,
	}, 10, now))

	require.NoError(t, store.SaveTokens(ctx, []TokenRecord{{
		TokenHash:   hashSecret(rawAccess),
		TokenType:   "access",
		ClientID:    "av_client_1",
		SubjectHash: hashSecret(rawEmail),
		Scope:       "mcp:read",
		Resource:    "https://mcp.example.com/mcp",
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now,
	}}, now))
	require.NoError(t, store.Close())

	// Reopen in place and confirm schema version and persisted records survived.
	store2, err := OpenStore(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store2.Close() })

	gotClient, err := store2.GetClient(ctx, "av_client_1")
	require.NoError(t, err)
	assert.Equal(t, "Test Connector", gotClient.ClientName)
	assert.Equal(t, []string{"https://claude.ai/api/mcp/auth_callback"}, gotClient.RedirectURIs)

	gotTok, err := store2.LookupAccessToken(ctx, hashSecret(rawAccess), now.Add(5*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, "av_client_1", gotTok.ClientID)

	// Confirm raw secrets, tokens, and emails are never written to SQLite in plaintext.
	rawDB, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rawDB.Close() })

	var userVersion, appID int
	require.NoError(t, rawDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion))
	require.NoError(t, rawDB.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID))
	assert.Equal(t, currentSchemaVersion, userVersion)
	assert.Equal(t, oauthApplicationID, appID)

	var secretBlob []byte
	require.NoError(t, rawDB.QueryRowContext(ctx, "SELECT client_secret_hash FROM oauth_clients WHERE client_id = ?", "av_client_1").Scan(&secretBlob))
	assert.NotEqual(t, []byte(rawSecret), secretBlob)
	assert.Len(t, secretBlob, 32)

	var tokBlob, subjBlob []byte
	require.NoError(t, rawDB.QueryRowContext(ctx, "SELECT token_hash, subject_hash FROM oauth_tokens WHERE client_id = ?", "av_client_1").Scan(&tokBlob, &subjBlob))
	assert.NotEqual(t, []byte(rawAccess), tokBlob)
	assert.NotEqual(t, []byte(rawEmail), subjBlob)
	assert.Len(t, tokBlob, 32)
	assert.Len(t, subjBlob, 32)
}

func TestStoreRefusesForeignApplicationIDAndNewerSchema(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("foreign_application_id", func(t *testing.T) {
		t.Parallel()
		dbPath := filepath.Join(t.TempDir(), "other.db")
		rawDB, err := sql.Open("sqlite3", dbPath)
		require.NoError(t, err)
		_, err = rawDB.ExecContext(ctx, "PRAGMA application_id = 123456; CREATE TABLE t(x INT);")
		require.NoError(t, err)
		require.NoError(t, rawDB.Close())

		_, err = OpenStore(ctx, dbPath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected SQLite application_id")
	})

	t.Run("newer_schema_version", func(t *testing.T) {
		t.Parallel()
		dbPath := filepath.Join(t.TempDir(), "future.db")
		s, err := OpenStore(ctx, dbPath)
		require.NoError(t, err)
		_, err = s.db.ExecContext(ctx, "PRAGMA user_version = 999")
		require.NoError(t, err)
		require.NoError(t, s.Close())

		_, err = OpenStore(ctx, dbPath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "newer than supported version")
	})
}

func TestStoreEvictsIdleClientsAtLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "oauth.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	makeClient := func(id string, created time.Time) Client {
		return Client{
			ClientID:                id,
			RedirectURIs:            []string{"https://claude.ai/api/mcp/auth_callback"},
			GrantTypes:              []string{"authorization_code"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
			CreatedAt:               created,
		}
	}

	require.NoError(t, store.RegisterClient(ctx, makeClient("c1", now), 2, now))
	require.NoError(t, store.RegisterClient(ctx, makeClient("c2", now.Add(time.Minute)), 2, now.Add(time.Minute)))
	// Give c1 an active token so c2 (idle) is evicted instead of c1.
	require.NoError(t, store.SaveTokens(ctx, []TokenRecord{{
		TokenHash:   hashSecret("active-tok"),
		TokenType:   "access",
		ClientID:    "c1",
		SubjectHash: hashSecret("alice@example.com"),
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now,
	}}, now))

	require.NoError(t, store.RegisterClient(ctx, makeClient("c3", now.Add(2*time.Minute)), 2, now.Add(2*time.Minute)))

	_, err = store.GetClient(ctx, "c1")
	require.NoError(t, err, "client with active token must survive eviction")
	_, err = store.GetClient(ctx, "c2")
	require.ErrorIs(t, err, ErrNotFound, "idle client should be evicted")
	_, err = store.GetClient(ctx, "c3")
	require.NoError(t, err)
}
