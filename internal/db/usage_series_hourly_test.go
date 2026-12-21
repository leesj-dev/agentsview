package db

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/money"
)

func seedUsageSeriesHourly(t *testing.T, d *DB) {
	t.Helper()
	require.NoError(t, d.UpsertModelPricing([]ModelPricing{
		{
			ModelPattern: "model-a", InputPerMTok: money.MustParseDollars("3.0"),
			OutputPerMTok: money.MustParseDollars("15.0"),
		},
		{
			ModelPattern: "model-b", InputPerMTok: money.MustParseDollars("1.0"),
			OutputPerMTok: money.MustParseDollars("5.0"),
		},
	}))
	insertSession(t, d, "s1", "proj", func(s *Session) {
		s.Agent = "claude"
		s.StartedAt = new("2026-12-10T20:00:00Z")
	})
	insertSession(t, d, "s2", "proj", func(s *Session) {
		s.Agent = "codex"
		s.StartedAt = new("2026-12-10T20:00:00Z")
	})
	usage := func(session string, ord int, ts, model, tokens string) Message {
		m := asstMsgAt(session, ord, "reply", ts)
		m.Model = model
		m.TokenUsage = jsontext.Value(tokens)
		return m
	}
	insertMessages(t, d,
		// Asia/Seoul is UTC+9: 2026-12-10T15:30Z is 2026-12-11 00:30 local.
		usage("s1", 0, "2026-12-10T15:30:00Z", "model-a", `{"input_tokens":1000,"output_tokens":500}`),
		usage("s1", 1, "2026-12-10T15:45:00Z", "model-a", `{"input_tokens":200,"output_tokens":100,"cache_read_input_tokens":50}`),
		usage("s2", 0, "2026-12-10T17:10:00Z", "model-b", `{"input_tokens":4000,"output_tokens":1000}`),
		usage("s1", 2, "2026-12-11T05:00:00Z", "model-a", `{"input_tokens":10,"output_tokens":10}`),
		// Before and after the requested local day.
		usage("s1", 3, "2026-12-10T14:59:00Z", "model-a", `{"input_tokens":7,"output_tokens":7}`),
		usage("s1", 4, "2026-12-11T15:00:00Z", "model-a", `{"input_tokens":9,"output_tokens":9}`),
	)
}

func TestGetUsageSeriesHourlyBucketsByLocalHour(t *testing.T) {
	d := testDB(t)
	seedUsageSeriesHourly(t, d)
	f := UsageFilter{
		From: "2026-12-11", To: "2026-12-11", Timezone: "Asia/Seoul",
		Breakdowns: true,
	}

	res, err := d.GetUsageSeriesHourly(t.Context(), f)
	require.NoError(t, err)
	require.Len(t, res.Hours, 24)
	for i, h := range res.Hours {
		assert.Equal(t, time.Date(2026, 12, 11, i, 0, 0, 0, h.Start.Location()), h.Start)
	}

	midnight := res.Hours[0]
	require.Len(t, midnight.ModelBreakdowns, 1)
	assert.Equal(t, "model-a", midnight.ModelBreakdowns[0].ModelName)
	assert.Equal(t, 1200, midnight.ModelBreakdowns[0].InputTokens)
	assert.Equal(t, 600, midnight.ModelBreakdowns[0].OutputTokens)
	assert.Equal(t, 50, midnight.ModelBreakdowns[0].CacheReadTokens)
	require.Len(t, midnight.AgentBreakdowns, 1)
	assert.Equal(t, "claude", midnight.AgentBreakdowns[0].Agent)

	assert.Equal(t, "model-b", res.Hours[2].ModelBreakdowns[0].ModelName)
	assert.Equal(t, "codex", res.Hours[2].AgentBreakdowns[0].Agent)
	assert.Equal(t, 20, res.Hours[14].ModelBreakdowns[0].InputTokens+res.Hours[14].ModelBreakdowns[0].OutputTokens)
	assert.Empty(t, res.Hours[1].ModelBreakdowns)
}

func TestGetUsageSeriesHourlyMatchesDailyTotals(t *testing.T) {
	d := testDB(t)
	seedUsageSeriesHourly(t, d)
	f := UsageFilter{
		From: "2026-12-11", To: "2026-12-11", Timezone: "Asia/Seoul",
		Breakdowns: true,
	}
	hourly, err := d.GetUsageSeriesHourly(t.Context(), f)
	require.NoError(t, err)
	daily, err := d.getDailyUsageLegacy(t.Context(), f)
	require.NoError(t, err)
	require.Len(t, daily.Daily, 1)

	var in, out, cw, cr int
	var cost money.Money
	for _, h := range hourly.Hours {
		for _, m := range h.ModelBreakdowns {
			in += m.InputTokens
			out += m.OutputTokens
			cw += m.CacheCreationTokens
			cr += m.CacheReadTokens
			var err error
			cost, err = money.Add(cost, m.Cost)
			require.NoError(t, err)
		}
	}
	day := daily.Daily[0]
	assert.Equal(t, day.InputTokens, in)
	assert.Equal(t, day.OutputTokens, out)
	assert.Equal(t, day.CacheCreationTokens, cw)
	assert.Equal(t, day.CacheReadTokens, cr)
	assert.Equal(t, day.TotalCost, cost)
	assert.Positive(t, cost.Microdollars)
}

func TestUsageSeriesHourSlotsDaylightSaving(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	spring, err := UsageSeriesHourSlots("2026-03-08", "2026-03-08", loc)
	require.NoError(t, err)
	assert.Len(t, spring, 23)
	fall, err := UsageSeriesHourSlots("2026-11-01", "2026-11-01", loc)
	require.NoError(t, err)
	assert.Len(t, fall, 25)
	_, err = UsageSeriesHourSlots("2026-01-01", "2026-03-01", loc)
	require.Error(t, err)
}
