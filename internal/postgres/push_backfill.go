package postgres

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/storage"
)

// fullPushBackfillKeys is the frozen set of legacy backfill markers that still
// force a full push. New column or metadata backfills must use a targeted pass
// instead of adding to this list.
var fullPushBackfillKeys = []string{
	sessionAliasBackfillStateKey,
	sessionProvenanceBackfillStateKey,
	transcriptRevisionBackfillStateKey,
	messageDialogueBackfillStateKey,
	timestampNormalizationBackfillStateKey,
}

// targetedBackfillKeys lists backfill markers handled by targeted column or
// table updates instead of forcing a full archive push.
var targetedBackfillKeys = map[string]bool{
	externalParentBackfillStateKey:         true,
	relationshipProvenanceBackfillStateKey: true,
	commitLinksBackfillStateKey:            true,
}

var targetedBackfillReasons = map[string]bool{
	"backfilling external parents":                true,
	"backfilling session relationship provenance": true,
	"backfilling commit links":                    true,
}

const targetedBackfillChunkSize = 1000

func backfillNeeded(ctx context.Context, local syncStateStore, key string) (bool, error) {
	done, err := local.GetSyncState(ctx, key)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", key, err)
	}
	return done != "1", nil
}

// canRetireTargetedBackfillRun reports whether an interrupted full push
// recorded by an earlier release (such as 0.50.0) was started solely for
// backfills that now run as targeted passes, and can safely be retired on an
// unfiltered scope that still holds its push watermark. Filtered full pushes
// clear their watermark at start and still need a full push to reconcile.
func canRetireTargetedBackfillRun(
	run fullPushRun, full, requestedFull, filtered bool,
	lastPush, boundaryState string,
) bool {
	if full || requestedFull || filtered {
		return false
	}
	if lastPush == "" && boundaryState == "" {
		return false
	}
	if !targetedBackfillReasons[run.Reason] || len(run.Backfills) == 0 {
		return false
	}
	for _, key := range run.Backfills {
		if !targetedBackfillKeys[key] {
			return false
		}
	}
	return true
}

func pgOwnerMatchSQL(alias string, markerParam, machineExpr, legacyParam string) string {
	return fmt.Sprintf(
		"(%s.owner_marker = %s OR (%s.owner_marker = '' AND (%s.machine = %s OR %s.machine IN ('', 'local') OR %s.machine = ANY(%s::text[]))))",
		alias, markerParam, alias, alias, machineExpr, alias, alias, legacyParam,
	)
}

func (s *Sync) appendPGProjectScope(alias string, where []string, args []any) ([]string, []any) {
	if len(s.projects) > 0 {
		args = append(args, s.projects)
		where = append(where, fmt.Sprintf("%s.project = ANY($%d::text[])", alias, len(args)))
	}
	if len(s.excludeProjects) > 0 {
		args = append(args, s.excludeProjects)
		where = append(where, fmt.Sprintf("%s.project <> ALL($%d::text[])", alias, len(args)))
	}
	return where, args
}

func normalizeLegacyMachinesArg(machines []string) []string {
	if machines == nil {
		return []string{}
	}
	return machines
}

// runTargetedBackfills executes only the missing targeted upgrade backfills
// after an incremental push has already delivered new and changed sessions.
func (s *Sync) runTargetedBackfills(
	ctx context.Context,
	state syncStateStore,
	markerID string,
	legacyMarkerMachines []string,
	externalParentNeeded, relationshipProvenanceNeeded, commitLinksNeeded bool,
	onProgress func(storage.PushProgress),
) error {
	if externalParentNeeded {
		if err := s.backfillExternalParents(ctx, markerID, legacyMarkerMachines, onProgress); err != nil {
			return err
		}
		if err := markBackfillDone(ctx, state, externalParentBackfillStateKey); err != nil {
			return err
		}
	}
	if relationshipProvenanceNeeded {
		if err := s.backfillRelationshipProvenance(ctx, markerID, legacyMarkerMachines, onProgress); err != nil {
			return err
		}
		if err := markBackfillDone(ctx, state, relationshipProvenanceBackfillStateKey); err != nil {
			return err
		}
	}
	if commitLinksNeeded {
		if err := s.backfillCommitLinks(ctx, markerID, legacyMarkerMachines, onProgress); err != nil {
			return err
		}
		if err := markBackfillDone(ctx, state, commitLinksBackfillStateKey); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sync) backfillExternalParents(
	ctx context.Context,
	markerID string,
	legacyMarkerMachines []string,
	onProgress func(storage.PushProgress),
) error {
	start := time.Now()
	localParents, err := s.local.ListScopedSessionExternalParents(ctx, s.projects, s.excludeProjects)
	if err != nil {
		return err
	}
	legacyArg := normalizeLegacyMachinesArg(legacyMarkerMachines)

	// Read owned PG rows that currently have a non-empty external parent so we
	// both skip already-matching rows and clear any stale PG value.
	where := []string{
		pgOwnerMatchSQL("s", "$1", "$2", "$3"),
		"s.external_parent_session_id IS NOT NULL",
		"s.external_parent_session_id <> ''",
	}
	args := []any{markerID, s.machine, legacyArg}
	where, args = s.appendPGProjectScope("s", where, args)
	rows, err := s.pg.QueryContext(ctx,
		"SELECT s.id, s.external_parent_session_id FROM sessions s WHERE "+strings.Join(where, " AND "),
		args...,
	)
	if err != nil {
		return fmt.Errorf("reading pg external parents for backfill: %w", err)
	}
	pgParents := make(map[string]string)
	for rows.Next() {
		var id, parent string
		if err := rows.Scan(&id, &parent); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scanning pg external parent for backfill: %w", err)
		}
		pgParents[id] = parent
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterating pg external parents for backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}

	type parentUpdate struct {
		id            string
		parentID      string
		pushedMachine string
	}
	var updates []parentUpdate
	for id, local := range localParents {
		want := sanitizePG(local.ParentSessionID)
		if pgParents[id] == want {
			continue
		}
		updates = append(updates, parentUpdate{
			id:            id,
			parentID:      want,
			pushedMachine: db.MirroredSessionMachine(db.Session{Machine: local.Machine}, s.machine),
		})
	}
	for id := range pgParents {
		if _, ok := localParents[id]; ok {
			continue
		}
		updates = append(updates, parentUpdate{
			id:            id,
			parentID:      "",
			pushedMachine: s.machine,
		})
	}
	if len(updates) == 0 {
		log.Printf("pgsync: targeted external parent backfill: 0 session(s) to update (%s)", time.Since(start).Round(time.Millisecond))
		return nil
	}
	slices.SortFunc(updates, func(a, b parentUpdate) int {
		return strings.Compare(a.id, b.id)
	})

	ownerMatch := pgOwnerMatchSQL("s", "$4", "v.pushed_machine", "$5")
	query := `UPDATE sessions AS s
		SET external_parent_session_id = NULLIF(v.parent_id, ''),
		    updated_at = NOW()
		FROM unnest($1::text[], $2::text[], $3::text[]) AS v(id, parent_id, pushed_machine)
		WHERE s.id = v.id
		  AND ` + ownerMatch + `
		  AND s.external_parent_session_id IS DISTINCT FROM NULLIF(v.parent_id, '')`

	var updated int64
	for offset := 0; offset < len(updates); offset += targetedBackfillChunkSize {
		end := min(offset+targetedBackfillChunkSize, len(updates))
		chunk := updates[offset:end]
		ids := make([]string, len(chunk))
		parents := make([]string, len(chunk))
		machines := make([]string, len(chunk))
		for i, u := range chunk {
			ids[i] = u.id
			parents[i] = u.parentID
			machines[i] = u.pushedMachine
		}
		res, err := s.pg.ExecContext(ctx, query, ids, parents, machines, markerID, legacyArg)
		if err != nil {
			return fmt.Errorf("backfilling pg external parents: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			updated += n
		}
		if onProgress != nil {
			onProgress(storage.PushProgress{
				Phase:         "preparing",
				SessionsDone:  end,
				SessionsTotal: len(updates),
			})
		}
	}
	log.Printf("pgsync: targeted external parent backfill updated %d/%d session(s) in %s",
		updated, len(updates), time.Since(start).Round(time.Millisecond))
	return nil
}

func (s *Sync) backfillRelationshipProvenance(
	ctx context.Context,
	markerID string,
	legacyMarkerMachines []string,
	onProgress func(storage.PushProgress),
) error {
	start := time.Now()
	localRows, err := s.local.ListScopedRelationshipProvenance(ctx, s.projects, s.excludeProjects)
	if err != nil {
		return err
	}
	if len(localRows) == 0 {
		return nil
	}
	legacyArg := normalizeLegacyMachinesArg(legacyMarkerMachines)
	ownerMatch := pgOwnerMatchSQL("s", "$7", "v.pushed_machine", "$8")
	query := `UPDATE sessions AS s
		SET parser_relationship_type = v.parser_relationship_type,
		    relationship_inferred = v.relationship_inferred,
		    spawn_linked = v.spawn_linked,
		    relationship_type = v.relationship_type,
		    updated_at = NOW()
		FROM unnest($1::text[], $2::text[], $3::boolean[], $4::boolean[], $5::text[], $6::text[])
		     AS v(id, parser_relationship_type, relationship_inferred, spawn_linked, relationship_type, pushed_machine)
		WHERE s.id = v.id
		  AND ` + ownerMatch + `
		  AND (
		    s.parser_relationship_type IS DISTINCT FROM v.parser_relationship_type
		    OR s.relationship_inferred IS DISTINCT FROM v.relationship_inferred
		    OR s.spawn_linked IS DISTINCT FROM v.spawn_linked
		    OR s.relationship_type IS DISTINCT FROM v.relationship_type
		  )`

	var updated int64
	for offset := 0; offset < len(localRows); offset += targetedBackfillChunkSize {
		end := min(offset+targetedBackfillChunkSize, len(localRows))
		chunk := localRows[offset:end]
		ids := make([]string, len(chunk))
		parserRels := make([]string, len(chunk))
		inferred := make([]bool, len(chunk))
		spawnLinked := make([]bool, len(chunk))
		relTypes := make([]string, len(chunk))
		machines := make([]string, len(chunk))
		for i, r := range chunk {
			ids[i] = r.ID
			parserRels[i] = sanitizePG(r.ParserRelationshipType)
			inferred[i] = r.RelationshipInferred
			spawnLinked[i] = r.SpawnLinked
			relTypes[i] = sanitizePG(r.RelationshipType)
			machines[i] = db.MirroredSessionMachine(db.Session{Machine: r.Machine}, s.machine)
		}
		res, err := s.pg.ExecContext(ctx, query,
			ids, parserRels, inferred, spawnLinked, relTypes, machines,
			markerID, legacyArg,
		)
		if err != nil {
			return fmt.Errorf("backfilling pg session relationship provenance: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			updated += n
		}
		if onProgress != nil {
			onProgress(storage.PushProgress{
				Phase:         "preparing",
				SessionsDone:  end,
				SessionsTotal: len(localRows),
			})
		}
	}
	log.Printf("pgsync: targeted relationship provenance backfill updated %d/%d session(s) in %s",
		updated, len(localRows), time.Since(start).Round(time.Millisecond))
	return nil
}

func (s *Sync) backfillCommitLinks(
	ctx context.Context,
	markerID string,
	legacyMarkerMachines []string,
	onProgress func(storage.PushProgress),
) error {
	start := time.Now()
	legacyArg := normalizeLegacyMachinesArg(legacyMarkerMachines)

	// 1. Delete legacy transcript-scraped or non-full-SHA commit_links on
	// owned in-scope sessions in a single statement and bump updated_at for
	// touched sessions.
	ownerWhere := []string{pgOwnerMatchSQL("s", "$1", "$2", "$3")}
	ownerArgs := []any{markerID, s.machine, legacyArg}
	ownerWhere, ownerArgs = s.appendPGProjectScope("s", ownerWhere, ownerArgs)
	ownerFilter := strings.Join(ownerWhere, " AND ")

	tx, err := s.pg.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning pg commit links backfill cleanup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	delRows, err := tx.QueryContext(ctx,
		`DELETE FROM commit_links
		 WHERE NOT retained
		   AND (call_index <> -1 OR length(sha) NOT IN (40, 64) OR sha !~ '^[0-9a-f]+$')
		   AND session_id IN (SELECT s.id FROM sessions s WHERE `+ownerFilter+`)
		 RETURNING session_id`,
		ownerArgs...,
	)
	if err != nil {
		return fmt.Errorf("deleting legacy pg commit links: %w", err)
	}
	touchedSet := make(map[string]struct{})
	for delRows.Next() {
		var id string
		if err := delRows.Scan(&id); err != nil {
			_ = delRows.Close()
			return fmt.Errorf("scanning deleted legacy pg commit link session id: %w", err)
		}
		touchedSet[id] = struct{}{}
	}
	if err := delRows.Err(); err != nil {
		_ = delRows.Close()
		return fmt.Errorf("iterating deleted legacy pg commit links: %w", err)
	}
	if err := delRows.Close(); err != nil {
		return err
	}
	if len(touchedSet) > 0 {
		touchedIDs := make([]string, 0, len(touchedSet))
		for id := range touchedSet {
			touchedIDs = append(touchedIDs, id)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET updated_at = NOW() WHERE id = ANY($1::text[])`,
			touchedIDs,
		); err != nil {
			return fmt.Errorf("bumping updated_at after legacy commit link cleanup: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing legacy pg commit links cleanup: %w", err)
	}

	// 2. Read local in-scope trailer commit links and remaining PG live
	// commit links for owned in-scope sessions, then replace only differing
	// owned sessions.
	localLinks, err := s.local.ListScopedCommitLinkRows(ctx, s.projects, s.excludeProjects)
	if err != nil {
		return err
	}
	pgRows, err := s.pg.QueryContext(ctx,
		`SELECT c.session_id,c.sha,c.branch,c.subject,c.repository,c.origin,
		        c.message_ordinal,c.call_index,c.tool_use_id,c.committed_at,
		        c.turn_ordinal,c.turn_text,c.project,c.retained
		 FROM commit_links c
		 JOIN sessions s ON s.id = c.session_id
		 WHERE NOT c.retained AND `+ownerFilter,
		ownerArgs...,
	)
	if err != nil {
		return fmt.Errorf("reading pg commit links for backfill: %w", err)
	}
	pgLinks := make(map[string]map[publishedCommitLink]struct{})
	for pgRows.Next() {
		var l publishedCommitLink
		if err := pgRows.Scan(
			&l.sessionID, &l.sha, &l.branch, &l.subject, &l.repository, &l.origin,
			&l.messageOrdinal, &l.callIndex, &l.toolUseID, &l.committedAt,
			&l.turnOrdinal, &l.turnText, &l.project, &l.retained,
		); err != nil {
			_ = pgRows.Close()
			return fmt.Errorf("scanning pg commit link for backfill: %w", err)
		}
		if pgLinks[l.sessionID] == nil {
			pgLinks[l.sessionID] = make(map[publishedCommitLink]struct{})
		}
		pgLinks[l.sessionID][l] = struct{}{}
	}
	if err := pgRows.Err(); err != nil {
		_ = pgRows.Close()
		return fmt.Errorf("iterating pg commit links for backfill: %w", err)
	}
	if err := pgRows.Close(); err != nil {
		return err
	}

	candidateSet := make(map[string]struct{}, len(localLinks)+len(pgLinks))
	var checkOwned []string
	for id := range pgLinks {
		candidateSet[id] = struct{}{}
	}
	for id := range localLinks {
		candidateSet[id] = struct{}{}
		if _, alreadyOwned := pgLinks[id]; !alreadyOwned {
			checkOwned = append(checkOwned, id)
		}
	}

	// Only write commit links for sessions that exist in PG and are owned by
	// this pusher (leaving foreign-owned or excluded/unpushed sessions alone).
	owned := make(map[string]bool, len(candidateSet))
	for id := range pgLinks {
		owned[id] = true
	}
	for offset := 0; offset < len(checkOwned); offset += targetedBackfillChunkSize {
		end := min(offset+targetedBackfillChunkSize, len(checkOwned))
		chunk := checkOwned[offset:end]
		args := append([]any{chunk}, ownerArgs...)
		// Shift parameter indices in ownerFilter by +1 because $1 is chunk.
		shiftedOwner := fmt.Sprintf(
			"(s.owner_marker = $2 OR (s.owner_marker = '' AND (s.machine = $3 OR s.machine IN ('', 'local') OR s.machine = ANY($4::text[]))))",
		)
		where := []string{"s.id = ANY($1::text[])", shiftedOwner}
		if len(s.projects) > 0 {
			where = append(where, "s.project = ANY($5::text[])")
		}
		if len(s.excludeProjects) > 0 {
			idx := 5
			if len(s.projects) > 0 {
				idx = 6
			}
			where = append(where, fmt.Sprintf("s.project <> ALL($%d::text[])", idx))
		}
		oRows, err := s.pg.QueryContext(ctx,
			"SELECT s.id FROM sessions s WHERE "+strings.Join(where, " AND "),
			args...,
		)
		if err != nil {
			return fmt.Errorf("checking owned pg sessions for commit links backfill: %w", err)
		}
		for oRows.Next() {
			var id string
			if err := oRows.Scan(&id); err != nil {
				_ = oRows.Close()
				return fmt.Errorf("scanning owned pg session for commit links backfill: %w", err)
			}
			owned[id] = true
		}
		if err := oRows.Err(); err != nil {
			_ = oRows.Close()
			return fmt.Errorf("iterating owned pg sessions for commit links backfill: %w", err)
		}
		if err := oRows.Close(); err != nil {
			return err
		}
	}

	var toUpdate []string
	for id := range candidateSet {
		if !owned[id] {
			continue
		}
		if commitLinksMatch(pgLinks[id], localLinks[id]) {
			continue
		}
		toUpdate = append(toUpdate, id)
	}
	slices.Sort(toUpdate)

	const commitLinksBatch = 50
	for offset := 0; offset < len(toUpdate); offset += commitLinksBatch {
		end := min(offset+commitLinksBatch, len(toUpdate))
		chunk := toUpdate[offset:end]
		wtx, err := s.pg.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning pg commit links backfill batch: %w", err)
		}
		for _, id := range chunk {
			if err := writeCommitLinks(ctx, wtx, id, localLinks[id]); err != nil {
				_ = wtx.Rollback()
				return fmt.Errorf("backfilling pg commit links for %s: %w", id, err)
			}
		}
		if _, err := wtx.ExecContext(ctx,
			`UPDATE sessions SET updated_at = NOW() WHERE id = ANY($1::text[])`,
			chunk,
		); err != nil {
			_ = wtx.Rollback()
			return fmt.Errorf("bumping updated_at after commit links backfill: %w", err)
		}
		if err := wtx.Commit(); err != nil {
			return fmt.Errorf("committing pg commit links backfill batch: %w", err)
		}
		if onProgress != nil {
			onProgress(storage.PushProgress{
				Phase:         "preparing",
				SessionsDone:  end,
				SessionsTotal: len(toUpdate),
			})
		}
	}

	log.Printf("pgsync: targeted commit links backfill cleaned %d legacy session(s) and updated %d session(s) in %s",
		len(touchedSet), len(toUpdate), time.Since(start).Round(time.Millisecond))
	return nil
}
