package db

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func planLimitAccount(id string, fetched time.Time, resources string) PlanLimitAccount {
	return PlanLimitAccount{
		AccountID: id, ProviderKind: "codex", DisplayName: "Test " + id,
		Plan: "Pro", FetchedAt: fetched, ExpiresAt: fetched.Add(10 * time.Minute),
		Resources: jsontext.Value(resources), SourceSchema: "openusage.limits.v2",
		ObservedAt: fetched,
	}
}

func TestStorePlanLimitReadingKeepsNewerReading(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()
	base := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)

	require.NoError(t, d.StorePlanLimitReading(ctx, PlanLimitReading{
		Accounts:   []PlanLimitAccount{planLimitAccount("codex@aaaa", base, `{"session":{"used":42}}`)},
		ObservedAt: base,
	}))
	// An older reading must not replace the newer row, but the account was
	// still seen.
	require.NoError(t, d.StorePlanLimitReading(ctx, PlanLimitReading{
		Accounts: []PlanLimitAccount{planLimitAccount("codex@aaaa",
			base.Add(-time.Hour), `{"session":{"used":1}}`)},
		ObservedAt: base.Add(time.Minute),
	}))
	accounts, err := d.ListPlanLimitAccounts(ctx)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.JSONEq(t, `{"session":{"used":42}}`, string(accounts[0].Resources))
	assert.Equal(t, base, accounts[0].FetchedAt)
	assert.Equal(t, base.Add(time.Minute), accounts[0].ObservedAt)

	require.NoError(t, d.StorePlanLimitReading(ctx, PlanLimitReading{
		Accounts: []PlanLimitAccount{planLimitAccount("codex@aaaa",
			base.Add(time.Hour), `{"session":{"used":55}}`)},
		ObservedAt: base.Add(time.Hour),
	}))
	accounts, err = d.ListPlanLimitAccounts(ctx)
	require.NoError(t, err)
	assert.JSONEq(t, `{"session":{"used":55}}`, string(accounts[0].Resources))
}

func TestStorePlanLimitReadingKeepsVanishedAccount(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()
	base := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	require.NoError(t, d.StorePlanLimitReading(ctx, PlanLimitReading{
		Accounts: []PlanLimitAccount{
			planLimitAccount("codex@aaaa", base, `{}`),
			planLimitAccount("codex@bbbb", base, `{}`),
		},
		ObservedAt: base,
	}))
	require.NoError(t, d.StorePlanLimitReading(ctx, PlanLimitReading{
		Accounts:   []PlanLimitAccount{planLimitAccount("codex@aaaa", base.Add(time.Hour), `{}`)},
		ObservedAt: base.Add(time.Hour),
	}))
	accounts, err := d.ListPlanLimitAccounts(ctx)
	require.NoError(t, err)
	require.Len(t, accounts, 2)
	assert.Equal(t, "codex@bbbb", accounts[1].AccountID)
	assert.Equal(t, base, accounts[1].ObservedAt)
}

func TestPlanLimitSamplesIgnoreDuplicatesAndPrune(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()
	base := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)
	used := func(v float64) *float64 { return &v }
	sample := func(at time.Time, v float64) PlanLimitSample {
		return PlanLimitSample{
			AccountID: "codex@aaaa", ResourceKey: "weekly", FetchedAt: at,
			Used: used(v), Limit: used(100), WindowSeconds: 7 * 24 * 3600,
			ResetsAt: base.Add(72 * time.Hour),
		}
	}
	reading := PlanLimitReading{Samples: []PlanLimitSample{
		sample(base.Add(-40*24*time.Hour), 1), sample(base, 10),
	}, ObservedAt: base}
	require.NoError(t, d.StorePlanLimitReading(ctx, reading))
	// The same key with another value is ignored, not replaced.
	reading.Samples = []PlanLimitSample{sample(base, 99)}
	require.NoError(t, d.StorePlanLimitReading(ctx, reading))

	got, err := d.ListPlanLimitSamplesForDay(ctx, base.Add(-time.Hour), 6*24*3600)
	require.NoError(t, err)
	require.Len(t, got, 2, "the latest sample at or before day start plus later ones")
	assert.InDelta(t, 1, *got[0].Used, 0.001)
	assert.InDelta(t, 10, *got[1].Used, 0.001)

	n, err := d.PrunePlanLimitSamples(ctx, base.Add(-PlanLimitSampleRetention))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
}
