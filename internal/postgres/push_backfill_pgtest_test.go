//go:build pgtest

package postgres

import (
	"database/sql"
	"encoding/json/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/storage"
)

type backfillSnapshotRow struct {
	ID                     string
	ExternalParent         string
	ParserRelationshipType string
	RelationshipInferred   bool
	SpawnLinked            bool
	RelationshipType       string
}

func readBackfillSnapshot(t *testing.T, pg *sql.DB, ids []string) map[string]backfillSnapshotRow {
	t.Helper()
	rows, err := pg.QueryContext(t.Context(), `
		SELECT id,
		       COALESCE(external_parent_session_id, ''),
		       COALESCE(parser_relationship_type, ''),
		       relationship_inferred,
		       spawn_linked,
		       relationship_type
		FROM sessions
		WHERE id = ANY($1::text[])
		ORDER BY id`, ids)
	require.NoError(t, err)
	defer rows.Close()
	out := make(map[string]backfillSnapshotRow, len(ids))
	for rows.Next() {
		var r backfillSnapshotRow
		require.NoError(t, rows.Scan(
			&r.ID, &r.ExternalParent, &r.ParserRelationshipType,
			&r.RelationshipInferred, &r.SpawnLinked, &r.RelationshipType,
		))
		out[r.ID] = r
	}
	require.NoError(t, rows.Err())
	return out
}

func seedBackfillParityFixture(t *testing.T, schema string, projects []string) (*db.DB, *Sync, *sql.DB) {
	t.Helper()
	pgURL := testPGSchemaURL(t, schema)
	fresh := takeFreshSchemaCopy(t, pgURL, schema)
	if !fresh {
		cleanNamedPGSchema(t, pgURL, schema)
	}
	pg, err := Open(t.Context(), pgURL, schema, true)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Close() })
	if !fresh {
		require.NoError(t, EnsureSchema(t.Context(), pg, schema))
	}

	local, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "local.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = local.Close() })
	ctx := t.Context()

	seedSession := func(s db.Session) {
		require.NoError(t, local.UpsertSession(ctx, s))
		require.NoError(t, local.InsertMessages(ctx, []db.Message{{
			SessionID: s.ID, Ordinal: 0, Role: "user", Content: "hi " + s.ID,
			ContentLength: len("hi " + s.ID), Timestamp: "2026-06-01T10:00:00Z",
		}}))
	}

	started := "2026-06-01T10:00:00Z"
	ended := "2026-06-01T10:05:00Z"
	seedSession(db.Session{
		ID: "launcher", Project: "proj-a", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	seedSession(db.Session{
		ID: "child-ext", Project: "proj-a", Machine: "local", Agent: "codex",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	_, err = local.SetSessionExternalParent(ctx, "child-ext", "launcher")
	require.NoError(t, err)

	seedSession(db.Session{
		ID: "stale-ext", Project: "proj-a", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	seedSession(db.Session{
		ID: "headless-auto", Project: "proj-a", Machine: "local", Agent: "claude",
		Entrypoint: "sdk-cli", RelationshipType: "subagent", IsAutomated: true,
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	seedSession(db.Session{
		ID: "out-of-scope", Project: "proj-b", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	_, err = local.SetSessionExternalParent(ctx, "out-of-scope", "launcher")
	require.NoError(t, err)

	// Record a full-SHA trailer commit link on launcher.
	sha := strings.Repeat("a", 40)
	require.NoError(t, local.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO commit_trailers (session_id, sha, branch, subject, repository, origin, committed_at, project)
			VALUES ('claude:launcher', ?, 'main', 'feat: test', '/repo', 'github.com/example/repo', '2026-06-01T10:02:00Z', 'proj-a')`,
			sha,
		)
		return err
	}))

	syncer, err := New(ctx, pgURL, schema, local, "host-a", true, storage.PusherOptions{Projects: projects})
	require.NoError(t, err)
	t.Cleanup(func() { _ = syncer.Close() })

	// Initial push puts everything into PG and sets all legacy backfill markers.
	_, err = syncer.Push(ctx, false, nil)
	require.NoError(t, err)

	// Seed a foreign-owned session in PG that shares no ownership with host-a.
	_, err = pg.ExecContext(ctx, `
		INSERT INTO sessions (
			id, machine, owner_marker, project, agent, created_at,
			external_parent_session_id, parser_relationship_type, relationship_type
		) VALUES (
			'foreign-sess', 'other-host', 'other-marker', 'proj-a', 'claude', NOW(),
			'foreign-parent', 'subagent', 'subagent'
		)`)
	require.NoError(t, err)
	// Also put a local row with the same ID so a broken ownership check would overwrite it.
	seedSession(db.Session{
		ID: "foreign-sess", Project: "proj-a", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})

	// Seed an excluded session that must never be resurrected by targeted backfills.
	_, err = pg.ExecContext(ctx, `INSERT INTO excluded_sessions (id) VALUES ('excluded-sess')`)
	require.NoError(t, err)
	seedSession(db.Session{
		ID: "excluded-sess", Project: "proj-a", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	_, err = local.SetSessionExternalParent(ctx, "excluded-sess", "launcher")
	require.NoError(t, err)

	// Simulate pre-0.50 PG state: NULL out new columns, set stale external parent,
	// add legacy scraped commit_links, and strip origin from trailer commit_links.
	_, err = pg.ExecContext(ctx, `
		UPDATE sessions
		SET external_parent_session_id = CASE WHEN id = 'stale-ext' THEN 'old-parent' ELSE NULL END,
		    parser_relationship_type = NULL,
		    relationship_inferred = FALSE,
		    spawn_linked = FALSE
		WHERE owner_marker <> 'other-marker'`)
	require.NoError(t, err)
	_, err = pg.ExecContext(ctx, `UPDATE commit_links SET origin = '' WHERE session_id = 'launcher'`)
	require.NoError(t, err)
	_, err = pg.ExecContext(ctx, `
		INSERT INTO commit_links (session_id, sha, branch, subject, repository, origin, turn_text, message_ordinal, call_index, tool_use_id, committed_at, project, retained)
		VALUES ('stale-ext', 'abc1234', 'main', 'legacy scraped', '/repo', '', '', 0, 0, 'tc-1', '2026-06-01T10:01:00Z', 'proj-a', FALSE)`)
	require.NoError(t, err)

	// Clear only the three v0.49/v0.50 targeted backfill markers.
	state := syncer.effectiveSyncState()
	for _, key := range []string{
		externalParentBackfillStateKey,
		relationshipProvenanceBackfillStateKey,
		commitLinksBackfillStateKey,
	} {
		require.NoError(t, state.SetSyncState(ctx, key, ""))
	}

	// Add a brand-new local session to prove incremental push delivers it
	// without forcing a full push.
	seedSession(db.Session{
		ID: "fresh-new", Project: "proj-a", Machine: "local", Agent: "claude",
		StartedAt: &started, EndedAt: &ended, MessageCount: 1, UserMessageCount: 1,
	})
	return local, syncer, pg
}

func TestTargetedBackfillsMatchFullPush(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		projects []string
		checkIDs []string
	}{
		{
			name:     "unfiltered",
			checkIDs: []string{"launcher", "child-ext", "stale-ext", "headless-auto", "out-of-scope", "fresh-new"},
		},
		{
			name:     "filtered",
			projects: []string{"proj-a"},
			checkIDs: []string{"launcher", "child-ext", "stale-ext", "headless-auto", "fresh-new"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()

			_, targetedSyncer, targetedPG := seedBackfillParityFixture(t, pgPushTestSchema, tc.projects)
			_, fullSyncer, fullPG := seedBackfillParityFixture(t, "backfill_full_test", tc.projects)

			targetedRes, err := targetedSyncer.Push(ctx, false, nil)
			require.NoError(t, err)
			assert.False(t, targetedRes.Full, "missing targeted backfill markers must NOT force a full push")
			assert.Equal(t, 1, targetedRes.SessionsPushed, "only the newly added session should take the per-session push path")

			fullRes, err := fullSyncer.Push(ctx, true, nil)
			require.NoError(t, err)
			assert.True(t, fullRes.Full)

			// Differential parity on all owned in-scope session rows.
			gotRows := readBackfillSnapshot(t, targetedPG, tc.checkIDs)
			wantRows := readBackfillSnapshot(t, fullPG, tc.checkIDs)
			assert.Equal(t, wantRows, gotRows, "targeted backfills must match a forced full push row-for-row")

			// Commit links: launcher origin restored, stale-ext legacy scraped row removed.
			gotLinks, err := publishedCommitLinks(ctx, targetedPG, tc.checkIDs)
			require.NoError(t, err)
			wantLinks, err := publishedCommitLinks(ctx, fullPG, tc.checkIDs)
			require.NoError(t, err)
			assert.Equal(t, wantLinks, gotLinks, "targeted commit links backfill must match a forced full push")
			assert.Empty(t, gotLinks["stale-ext"], "legacy scraped commit link must be deleted")
			require.Len(t, gotLinks["launcher"], 1)

			// Foreign-owned session must remain untouched.
			foreign := readBackfillSnapshot(t, targetedPG, []string{"foreign-sess"})["foreign-sess"]
			assert.Equal(t, "foreign-parent", foreign.ExternalParent)
			assert.Equal(t, "subagent", foreign.ParserRelationshipType)

			// Excluded session must not be resurrected.
			var excludedCount int
			require.NoError(t, targetedPG.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM sessions WHERE id = 'excluded-sess'`,
			).Scan(&excludedCount))
			assert.Zero(t, excludedCount)

			// Subsequent push is an empty incremental no-op.
			nextRes, err := targetedSyncer.Push(ctx, false, nil)
			require.NoError(t, err)
			assert.False(t, nextRes.Full)
			assert.Zero(t, nextRes.SessionsPushed)
		})
	}
}

func TestRetireInterruptedV50FullPushRunOnUpgrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, syncer, pg := seedBackfillParityFixture(t, pgPushTestSchema, nil)
	state := syncer.effectiveSyncState()
	markerID, err := syncer.pushMarkerID(ctx)
	require.NoError(t, err)

	// Persist an interrupted full push record exactly like v0.50.0 leaves behind.
	interrupted := fullPushRun{
		Reason:            "backfilling external parents",
		TargetFingerprint: syncer.targetFingerprint,
		ArchiveID:         syncer.archiveID,
		MarkerID:          markerID,
		DataVersion:       db.CurrentDataVersion(),
		Backfills: []string{
			commitLinksBackfillStateKey,
			externalParentBackfillStateKey,
			relationshipProvenanceBackfillStateKey,
		},
		Sessions: map[string]string{"launcher": "deadbeef"},
	}
	raw, err := json.Marshal(interrupted)
	require.NoError(t, err)
	require.NoError(t, state.SetSyncState(ctx, fullPushRunStateKey, string(raw)))

	res, err := syncer.Push(ctx, false, nil)
	require.NoError(t, err)
	assert.False(t, res.Full, "interrupted targeted-backfill-only full push must retire instead of resuming")
	assert.Equal(t, 1, res.SessionsPushed, "only the newly added session should push per-session")

	storedRun, err := state.GetSyncState(ctx, fullPushRunStateKey)
	require.NoError(t, err)
	assert.Empty(t, storedRun, "retired full push run record must be cleared after targeted backfills finish")

	got := readBackfillSnapshot(t, pg, []string{"child-ext", "stale-ext"})
	assert.Equal(t, "launcher", got["child-ext"].ExternalParent)
	assert.Empty(t, got["stale-ext"].ExternalParent)

	// Verify PG reset still triggers a full push even if a retired run was present.
	require.NoError(t, state.SetSyncState(ctx, fullPushRunStateKey, string(raw)))
	_, err = pg.ExecContext(ctx, `DELETE FROM sync_metadata WHERE key LIKE 'push_marker:%'`)
	require.NoError(t, err)
	resetRes, err := syncer.Push(ctx, false, nil)
	require.NoError(t, err)
	assert.True(t, resetRes.Full)
	assert.Equal(t, "PG push marker missing", resetRes.FullReason)
}
