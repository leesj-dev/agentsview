package server_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/money"
)

type seriesBody struct {
	Bucket   string `json:"bucket"`
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone"`
	Total    struct {
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	} `json:"total"`
	Buckets []struct {
		Start  string  `json:"start"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
		Models []struct {
			Model  string  `json:"model"`
			Tokens int     `json:"tokens"`
			Cost   float64 `json:"cost"`
		} `json:"models"`
	} `json:"buckets"`
	Models []struct {
		Model  string  `json:"model"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	} `json:"models"`
	Agents []struct {
		Agent  string  `json:"agent"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	} `json:"agents"`
}

func seedSeriesUsage(t *testing.T, te *testEnv) {
	t.Helper()
	require.NoError(t, te.db.UpsertModelPricing([]db.ModelPricing{
		{ModelPattern: "model-a", InputPerMTok: money.MustParseDollars("3.0"), OutputPerMTok: money.MustParseDollars("15.0")},
		{ModelPattern: "model-b", InputPerMTok: money.MustParseDollars("1.0"), OutputPerMTok: money.MustParseDollars("5.0")},
	}))
	msg := func(session string, ord int, ts, model, tokens string) db.Message {
		return db.Message{
			SessionID: session, Ordinal: ord, Role: "assistant", Content: "reply",
			ContentLength: 5, Timestamp: ts, Model: model, TokenUsage: jsontext.Value(tokens),
		}
	}
	te.seedSession(t, "claude-1", "proj", 3, func(s *db.Session) { s.Agent = "claude" })
	te.seedSession(t, "codex-1", "proj", 2, func(s *db.Session) { s.Agent = "codex" })
	require.NoError(t, te.db.ReplaceSessionMessages(t.Context(), "claude-1", []db.Message{
		// 2026-12-11 00:30 and 14:00 in Asia/Seoul (UTC+9).
		msg("claude-1", 0, "2026-12-10T15:30:00Z", "model-a", `{"input_tokens":1000,"output_tokens":500}`),
		msg("claude-1", 1, "2026-12-11T05:00:00Z", "model-a", `{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":25}`),
		// The previous local day.
		msg("claude-1", 2, "2026-12-09T20:00:00Z", "model-a", `{"input_tokens":70,"output_tokens":30}`),
	}))
	require.NoError(t, te.db.ReplaceSessionMessages(t.Context(), "codex-1", []db.Message{
		msg("codex-1", 0, "2026-12-10T17:10:00Z", "model-b", `{"input_tokens":4000,"output_tokens":1000}`),
		msg("codex-1", 1, "2026-12-11T20:00:00Z", "model-b", `{"input_tokens":1,"output_tokens":1}`),
	}))
}

func getSeries(t *testing.T, te *testEnv, query string) seriesBody {
	t.Helper()
	w := te.get(t, "/api/v1/usage/series?"+query)
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	var out seriesBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func TestUsageSeriesHourlyCoversEveryHourOfTheDay(t *testing.T) {
	te := setup(t)
	seedSeriesUsage(t, te)

	got := getSeries(t, te, "bucket=hour&from=2026-12-11&to=2026-12-11&timezone=Asia/Seoul&include_automated=true")
	assert.Equal(t, "hour", got.Bucket)
	assert.Equal(t, "Asia/Seoul", got.Timezone)
	require.Len(t, got.Buckets, 24)
	assert.Equal(t, "2026-12-11T00:00:00+09:00", got.Buckets[0].Start)
	assert.Equal(t, "2026-12-11T23:00:00+09:00", got.Buckets[23].Start)

	assert.Equal(t, 1500, got.Buckets[0].Tokens)
	require.Len(t, got.Buckets[0].Models, 1)
	assert.Equal(t, "model-a", got.Buckets[0].Models[0].Model)
	assert.Equal(t, 5000, got.Buckets[2].Tokens)
	assert.Equal(t, 175, got.Buckets[14].Tokens)
	assert.Zero(t, got.Buckets[1].Tokens)
	assert.Empty(t, got.Buckets[1].Models)

	var sum int
	var cost float64
	for _, b := range got.Buckets {
		sum += b.Tokens
		cost += b.Cost
	}
	assert.Equal(t, 1500+5000+175, sum)
	assert.Equal(t, sum, got.Total.Tokens)
	assert.InDelta(t, cost, got.Total.Cost, 1e-9)
	assert.Positive(t, got.Total.Cost)

	require.Len(t, got.Models, 2)
	assert.Equal(t, "model-b", got.Models[0].Model, "ordered by tokens, largest first")
	assert.Equal(t, 5000, got.Models[0].Tokens)
	require.Len(t, got.Agents, 2)
	assert.Equal(t, "codex", got.Agents[0].Agent)
	assert.Equal(t, 5000, got.Agents[0].Tokens)
	assert.Equal(t, "claude", got.Agents[1].Agent)
	assert.Equal(t, 1675, got.Agents[1].Tokens)
}

func TestUsageSeriesDailyMatchesUsageSummary(t *testing.T) {
	te := setup(t)
	seedSeriesUsage(t, te)

	got := getSeries(t, te, "bucket=day&from=2026-12-08&to=2026-12-12&timezone=Asia/Seoul&include_automated=true")
	assert.Equal(t, "day", got.Bucket)
	require.Len(t, got.Buckets, 5, "every day in the range is present")
	assert.Equal(t, "2026-12-08T00:00:00+09:00", got.Buckets[0].Start)
	assert.Zero(t, got.Buckets[1].Tokens)
	assert.Equal(t, 100, got.Buckets[2].Tokens, "2026-12-09T20:00Z is 05:00 on the 10th in Seoul")
	assert.Equal(t, 1500+5000+175, got.Buckets[3].Tokens)
	assert.Equal(t, 2, got.Buckets[4].Tokens, "2026-12-11T20:00Z is 05:00 on the 12th in Seoul")
}

func TestUsageSeriesDefaultsAndValidation(t *testing.T) {
	te := setup(t)
	before := time.Now().UTC().Format("2006-01-02")

	hourly := getSeries(t, te, "bucket=hour")
	// The request may straddle UTC midnight.
	today := hourly.To
	assert.Contains(t, []string{before, time.Now().UTC().Format("2006-01-02")}, today)
	assert.Equal(t, today, hourly.From)
	assert.Len(t, hourly.Buckets, 24)
	assert.Equal(t, "UTC", hourly.Timezone)

	daily := getSeries(t, te, "")
	assert.Equal(t, "day", daily.Bucket)
	assert.Len(t, daily.Buckets, 30)
	assert.Equal(t, today, daily.To)

	for _, query := range []string{
		"bucket=week",
		"bucket=day&hours=24",
		"bucket=hour&hours=24&from=2026-12-11",
		"bucket=hour&from=2026-12-01&to=2026-12-20",
		"bucket=day&from=2025-01-01&to=2026-12-20",
		"from=2026-12-12&to=2026-12-01",
		"timezone=Not/AZone",
		"from=garbage&to=2026-12-01",
	} {
		w := te.get(t, "/api/v1/usage/series?"+query)
		assert.Equal(t, http.StatusBadRequest, w.Code, "%s: %s", query, w.Body.String())
	}
}

func TestUsageSeriesTrailingHours(t *testing.T) {
	te := setup(t)
	now := time.Now().UTC().Truncate(time.Hour)
	inWindow := now.Add(-2 * time.Hour).Format(time.RFC3339)
	outsideWindow := now.Add(-30 * time.Hour).Format(time.RFC3339)
	te.seedSession(t, "s-24h", "proj", 2, func(s *db.Session) { s.Agent = "claude" })
	require.NoError(t, te.db.ReplaceSessionMessages(t.Context(), "s-24h", []db.Message{
		{
			SessionID: "s-24h", Ordinal: 0, Role: "assistant", Content: "reply",
			ContentLength: 5, Timestamp: inWindow, Model: "model-a",
			TokenUsage: jsontext.Value(`{"input_tokens":100,"output_tokens":50}`),
		},
		{
			SessionID: "s-24h", Ordinal: 1, Role: "assistant", Content: "reply",
			ContentLength: 5, Timestamp: outsideWindow, Model: "model-a",
			TokenUsage: jsontext.Value(`{"input_tokens":900,"output_tokens":0}`),
		},
	}))

	got := getSeries(t, te, "bucket=hour&hours=24&timezone=UTC&include_automated=true")
	require.Len(t, got.Buckets, 24)
	assert.Equal(t, 150, got.Total.Tokens)
	assert.Equal(t, 150, got.Buckets[21].Tokens)
}
