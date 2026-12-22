package db

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"fmt"
	"time"
)

// PlanLimitTimeLayout is the fixed-width UTC layout used for every stored
// plan-limit timestamp, so comparing the text compares the instants.
const PlanLimitTimeLayout = "2006-01-02T15:04:05.000Z"

// PlanLimitSampleRetention is how long plan_limit_samples rows are kept.
const PlanLimitSampleRetention = 35 * 24 * time.Hour

// PlanLimitAccount is the latest reading of one provider account. Resources
// holds the resources object exactly as the limits command printed it.
type PlanLimitAccount struct {
	AccountID    string
	ProviderKind string
	DisplayName  string
	Plan         string
	FetchedAt    time.Time
	// ExpiresAt is zero when the source reported none.
	ExpiresAt    time.Time
	Resources    jsontext.Value
	SourceSchema string
	ObservedAt   time.Time
}

// PlanLimitSample is one reading of a consumption resource. Used, Limit,
// ResetsAt and WindowSeconds are nil or zero when the source did not report
// them.
type PlanLimitSample struct {
	AccountID     string
	ResourceKey   string
	FetchedAt     time.Time
	Used          *float64
	Limit         *float64
	ResetsAt      time.Time
	WindowSeconds int64
}

// PlanLimitReading is everything one successful run of the limits command
// reported, stored in one transaction.
type PlanLimitReading struct {
	Accounts   []PlanLimitAccount
	Samples    []PlanLimitSample
	ObservedAt time.Time
}

func formatPlanLimitTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(PlanLimitTimeLayout)
}

func parsePlanLimitTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(PlanLimitTimeLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// StorePlanLimitReading records a reading in one transaction. An account row
// changes only when its fetched_at is newer than the stored one, so an older
// reading never overwrites a newer one; observed_at still advances, because
// the account was seen. Samples are insert-or-ignore. Accounts missing from
// the reading keep their rows.
func (db *DB) StorePlanLimitReading(
	ctx context.Context, reading PlanLimitReading,
) error {
	if err := db.requireWritable(); err != nil {
		return err
	}
	db.mu.Lock()
	defer db.mu.Unlock()

	tx, err := db.getWriter().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning plan limit store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	observed := formatPlanLimitTime(reading.ObservedAt)
	for _, a := range reading.Accounts {
		var plan any
		if a.Plan != "" {
			plan = a.Plan
		}
		var expires any
		if !a.ExpiresAt.IsZero() {
			expires = formatPlanLimitTime(a.ExpiresAt)
		}
		fetched := formatPlanLimitTime(a.FetchedAt)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO plan_limit_accounts (
				account_id, provider_kind, display_name, plan, fetched_at,
				expires_at, resources_json, source_schema, observed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(account_id) DO UPDATE SET
				provider_kind = excluded.provider_kind,
				display_name = excluded.display_name,
				plan = excluded.plan,
				fetched_at = excluded.fetched_at,
				expires_at = excluded.expires_at,
				resources_json = excluded.resources_json,
				source_schema = excluded.source_schema
			WHERE excluded.fetched_at > plan_limit_accounts.fetched_at`,
			a.AccountID, a.ProviderKind, a.DisplayName, plan, fetched,
			expires, string(a.Resources), a.SourceSchema, observed,
		); err != nil {
			return fmt.Errorf("storing plan limit account: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE plan_limit_accounts SET observed_at = ?
			WHERE account_id = ? AND observed_at < ?`,
			observed, a.AccountID, observed,
		); err != nil {
			return fmt.Errorf("marking plan limit account seen: %w", err)
		}
	}
	for _, s := range reading.Samples {
		var resets any
		if !s.ResetsAt.IsZero() {
			resets = formatPlanLimitTime(s.ResetsAt)
		}
		var window any
		if s.WindowSeconds > 0 {
			window = s.WindowSeconds
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO plan_limit_samples (
				account_id, resource_key, fetched_at, used, limit_value,
				resets_at, window_seconds)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			s.AccountID, s.ResourceKey, formatPlanLimitTime(s.FetchedAt),
			s.Used, s.Limit, resets, window,
		); err != nil {
			return fmt.Errorf("storing plan limit sample: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing plan limit store: %w", err)
	}
	return nil
}

// PrunePlanLimitSamples deletes samples fetched before the cutoff.
func (db *DB) PrunePlanLimitSamples(
	ctx context.Context, before time.Time,
) (int64, error) {
	if err := db.requireWritable(); err != nil {
		return 0, err
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	res, err := db.getWriter().ExecContext(ctx,
		`DELETE FROM plan_limit_samples WHERE fetched_at < ?`,
		formatPlanLimitTime(before))
	if err != nil {
		return 0, fmt.Errorf("pruning plan limit samples: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListPlanLimitAccounts returns the latest reading of every account, ordered
// by provider kind then account id.
func (db *DB) ListPlanLimitAccounts(
	ctx context.Context,
) ([]PlanLimitAccount, error) {
	rows, err := db.getReader().QueryContext(ctx, `
		SELECT account_id, provider_kind, display_name, COALESCE(plan, ''),
			fetched_at, COALESCE(expires_at, ''), resources_json,
			source_schema, observed_at
		FROM plan_limit_accounts
		ORDER BY provider_kind, account_id`)
	if err != nil {
		return nil, fmt.Errorf("listing plan limit accounts: %w", err)
	}
	defer rows.Close()
	var out []PlanLimitAccount
	for rows.Next() {
		var a PlanLimitAccount
		var fetched, expires, resources, observed string
		if err := rows.Scan(&a.AccountID, &a.ProviderKind, &a.DisplayName,
			&a.Plan, &fetched, &expires, &resources, &a.SourceSchema,
			&observed); err != nil {
			return nil, fmt.Errorf("scanning plan limit account: %w", err)
		}
		a.FetchedAt = parsePlanLimitTime(fetched)
		a.ExpiresAt = parsePlanLimitTime(expires)
		a.ObservedAt = parsePlanLimitTime(observed)
		a.Resources = jsontext.Value(resources)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating plan limit accounts: %w", err)
	}
	return out, nil
}

// ListPlanLimitSamplesForDay returns, for every resource whose window is at
// least minWindowSeconds, its samples fetched at or after dayStart plus the
// latest sample at or before dayStart. Rows come ordered by account,
// resource and fetch time.
func (db *DB) ListPlanLimitSamplesForDay(
	ctx context.Context, dayStart time.Time, minWindowSeconds int64,
) ([]PlanLimitSample, error) {
	rows, err := db.getReader().QueryContext(ctx, `
		SELECT s.account_id, s.resource_key, s.fetched_at, s.used,
			s.limit_value, COALESCE(s.resets_at, ''), s.window_seconds
		FROM plan_limit_samples s
		WHERE s.window_seconds >= ?1
		  AND (s.fetched_at >= ?2 OR s.fetched_at = (
			SELECT MAX(b.fetched_at) FROM plan_limit_samples b
			WHERE b.account_id = s.account_id
			  AND b.resource_key = s.resource_key
			  AND b.window_seconds >= ?1
			  AND b.fetched_at <= ?2))
		ORDER BY s.account_id, s.resource_key, s.fetched_at`,
		minWindowSeconds, formatPlanLimitTime(dayStart))
	if err != nil {
		return nil, fmt.Errorf("listing plan limit samples: %w", err)
	}
	return scanPlanLimitSamples(rows)
}

// ListPlanLimitSamples returns every stored sample of one resource in fetch
// order.
func (db *DB) ListPlanLimitSamples(
	ctx context.Context, accountID, resourceKey string,
) ([]PlanLimitSample, error) {
	rows, err := db.getReader().QueryContext(ctx, `
		SELECT account_id, resource_key, fetched_at, used, limit_value,
			COALESCE(resets_at, ''), window_seconds
		FROM plan_limit_samples
		WHERE account_id = ? AND resource_key = ?
		ORDER BY fetched_at`, accountID, resourceKey)
	if err != nil {
		return nil, fmt.Errorf("listing plan limit samples: %w", err)
	}
	return scanPlanLimitSamples(rows)
}

// CountSampledPlanLimitAccounts counts a provider's accounts that have a
// sample fetched at or after since.
func (db *DB) CountSampledPlanLimitAccounts(
	ctx context.Context, providerKind string, since time.Time,
) (int, error) {
	var n int
	if err := db.getReader().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM plan_limit_accounts a
		WHERE a.provider_kind = ? AND EXISTS (
			SELECT 1 FROM plan_limit_samples s
			WHERE s.account_id = a.account_id AND s.fetched_at >= ?)`,
		providerKind, formatPlanLimitTime(since)).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting plan limit accounts: %w", err)
	}
	return n, nil
}

func scanPlanLimitSamples(rows *sql.Rows) ([]PlanLimitSample, error) {
	defer rows.Close()
	var out []PlanLimitSample
	for rows.Next() {
		var s PlanLimitSample
		var fetched, resets string
		var used, limit sql.NullFloat64
		var window sql.NullInt64
		if err := rows.Scan(&s.AccountID, &s.ResourceKey, &fetched, &used,
			&limit, &resets, &window); err != nil {
			return nil, fmt.Errorf("scanning plan limit sample: %w", err)
		}
		s.FetchedAt = parsePlanLimitTime(fetched)
		s.ResetsAt = parsePlanLimitTime(resets)
		if used.Valid {
			s.Used = &used.Float64
		}
		if limit.Valid {
			s.Limit = &limit.Float64
		}
		s.WindowSeconds = window.Int64
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating plan limit samples: %w", err)
	}
	return out, nil
}

// copyPlanLimitsTx carries the plan-limit tables from old_db into main when
// a rebuild swaps the archive. They hold readings no source file can
// reproduce.
func copyPlanLimitsTx(ctx context.Context, tx *sql.Tx) error {
	if oldDBHasTable(ctx, tx, "plan_limit_accounts") {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO main.plan_limit_accounts (
				account_id, provider_kind, display_name, plan, fetched_at,
				expires_at, resources_json, source_schema, observed_at)
			SELECT account_id, provider_kind, display_name, plan, fetched_at,
				expires_at, resources_json, source_schema, observed_at
			FROM old_db.plan_limit_accounts`); err != nil {
			return fmt.Errorf("copying plan limit accounts: %w", err)
		}
	}
	if oldDBHasTable(ctx, tx, "plan_limit_samples") {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO main.plan_limit_samples (
				account_id, resource_key, fetched_at, used, limit_value,
				resets_at, window_seconds)
			SELECT account_id, resource_key, fetched_at, used, limit_value,
				resets_at, window_seconds
			FROM old_db.plan_limit_samples`); err != nil {
			return fmt.Errorf("copying plan limit samples: %w", err)
		}
	}
	return nil
}
