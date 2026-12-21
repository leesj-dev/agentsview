package server

import (
	"context"
	"net/http"
	"sort"
	"time"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/money"
)

const (
	usageSeriesBucketHour = "hour"
	usageSeriesBucketDay  = "day"
	// usageSeriesMaxDays bounds a daily series.
	usageSeriesMaxDays = 366
	// usageSeriesMaxHourDays bounds an hourly series, which reads message
	// rows instead of daily rollups.
	usageSeriesMaxHourDays = 7
)

// UsageSeriesInput selects a usage time series: the usual usage filters plus
// the bucket size.
type UsageSeriesInput struct {
	UsageFilterInput
	Bucket string `query:"bucket" enum:"hour,day" default:"day" doc:"Bucket size: hour for ranges up to 7 days, day otherwise"`
	Hours  int    `query:"hours" minimum:"1" maximum:"168" doc:"Trailing hours ending at the current hour (hourly bucket only)"`
}

// UsageSeriesModel is one model's share of a bucket or of the whole range.
type UsageSeriesModel struct {
	Model  string  `json:"model"`
	Tokens int     `json:"tokens" doc:"Input, output, cache write and cache read tokens"`
	Cost   float64 `json:"cost" doc:"Estimated cost in US dollars"`
}

// UsageSeriesAgent is one agent's share of the whole range.
type UsageSeriesAgent struct {
	Agent  string  `json:"agent"`
	Tokens int     `json:"tokens"`
	Cost   float64 `json:"cost"`
}

// UsageSeriesTotal sums every bucket.
type UsageSeriesTotal struct {
	Tokens int     `json:"tokens"`
	Cost   float64 `json:"cost"`
}

// UsageSeriesBucket is one hour or day. Every slot in the range is present,
// with zeros when nothing was used.
type UsageSeriesBucket struct {
	Start  time.Time          `json:"start" doc:"Start of the bucket in the request timezone"`
	Tokens int                `json:"tokens"`
	Cost   float64            `json:"cost"`
	Models []UsageSeriesModel `json:"models"`
}

// UsageSeriesResponse is tokens and estimated cost over time, by model and by
// agent. Tokens and cost use the same definitions as the Usage dashboard.
type UsageSeriesResponse struct {
	Bucket   string              `json:"bucket" enum:"hour,day"`
	From     string              `json:"from"`
	To       string              `json:"to"`
	Timezone string              `json:"timezone"`
	Total    UsageSeriesTotal    `json:"total"`
	Buckets  []UsageSeriesBucket `json:"buckets"`
	Models   []UsageSeriesModel  `json:"models"`
	Agents   []UsageSeriesAgent  `json:"agents"`
}

type seriesSlot struct {
	start  time.Time
	models []db.ModelBreakdown
	agents []db.AgentBreakdown
}

func breakdownTokens(in, out, cacheWrite, cacheRead int) int {
	return in + out + cacheWrite + cacheRead
}

func dollars(m money.Money) float64 { return float64(m.Microdollars) / 1e6 }

func (s *Server) humaUsageSeries(
	ctx context.Context, in *UsageSeriesInput,
) (*jsonOutput[UsageSeriesResponse], error) {
	tz := in.Timezone
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "invalid timezone: "+tz)
	}
	in.Timezone = tz
	today := time.Now().In(loc)
	var startHour, endHour time.Time
	if in.Hours > 0 {
		if in.Bucket != usageSeriesBucketHour {
			return nil, apiError(http.StatusBadRequest, "hours is only supported with bucket=hour")
		}
		if in.From != "" || in.To != "" {
			return nil, apiError(http.StatusBadRequest, "hours cannot be combined with from or to")
		}
		endHour = time.Date(today.Year(), today.Month(), today.Day(), today.Hour(), 0, 0, 0, loc)
		startHour = endHour.Add(-time.Duration(in.Hours-1) * time.Hour)
		in.From = startHour.Format("2006-01-02")
		in.To = today.Format("2006-01-02")
	}
	if in.To == "" {
		in.To = today.Format("2006-01-02")
	}
	if in.From == "" {
		if in.Bucket == usageSeriesBucketHour {
			in.From = in.To
		} else {
			to, perr := time.ParseInLocation("2006-01-02", in.To, loc)
			if perr != nil {
				return nil, apiError(http.StatusBadRequest, "invalid date format: use YYYY-MM-DD")
			}
			in.From = to.AddDate(0, 0, -29).Format("2006-01-02")
		}
	}
	in.NoDefaultRange = true

	first, err1 := time.ParseInLocation("2006-01-02", in.From, loc)
	last, err2 := time.ParseInLocation("2006-01-02", in.To, loc)
	if err1 != nil || err2 != nil {
		return nil, apiError(http.StatusBadRequest, "invalid date format: use YYYY-MM-DD")
	}
	if first.After(last) {
		return nil, apiError(http.StatusBadRequest, "from must not be after to")
	}
	days := int(last.Sub(first).Hours()/24+0.5) + 1

	var slots []seriesSlot
	switch in.Bucket {
	case usageSeriesBucketHour:
		if days > usageSeriesMaxHourDays {
			return nil, apiError(http.StatusBadRequest, "hourly series cover at most 7 days")
		}
		local, ok := s.db.(*db.DB)
		if !ok {
			return nil, apiError(http.StatusNotImplemented,
				"hourly usage is available only on a server with a local archive")
		}
		f, ferr := s.usageFilterFromInput(ctx, in.UsageFilterInput)
		if ferr != nil {
			return nil, ferr
		}
		res, herr := local.GetUsageSeriesHourly(ctx, f)
		if herr != nil {
			return nil, usageSeriesError(herr)
		}
		for _, h := range res.Hours {
			if in.Hours > 0 && (h.Start.Before(startHour) || h.Start.After(endHour)) {
				continue
			}
			slots = append(slots, seriesSlot{start: h.Start, models: h.ModelBreakdowns, agents: h.AgentBreakdowns})
		}
	default:
		in.Bucket = usageSeriesBucketDay
		if days > usageSeriesMaxDays {
			return nil, apiError(http.StatusBadRequest, "daily series cover at most 366 days")
		}
		res, serr := s.sessions.UsageSummary(ctx, usageSummaryRequestFromInput(UsageSummaryInput{UsageFilterInput: in.UsageFilterInput}))
		if serr != nil {
			return nil, usageSummaryAPIError(serr)
		}
		byDate := make(map[string]db.DailyUsageEntry, len(res.Daily))
		for _, d := range res.Daily {
			byDate[d.Date] = d
		}
		for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
			entry := byDate[day.Format("2006-01-02")]
			slots = append(slots, seriesSlot{start: day, models: entry.ModelBreakdowns, agents: entry.AgentBreakdowns})
		}
	}

	body, err := buildUsageSeries(in.Bucket, in.From, in.To, tz, slots)
	if err != nil {
		return nil, internalError("usage series error", err)
	}
	return &jsonOutput[UsageSeriesResponse]{Body: body}, nil
}

func usageSeriesError(err error) error {
	if handled := handleHumaContextError(err); handled != nil {
		return handled
	}
	if handled := handleHumaReadOnly(err); handled != nil {
		return handled
	}
	return internalError("usage series error", err)
}

// buildUsageSeries folds per-slot breakdowns into the response. Per-slot
// tokens and cost sum the model rows, which cover every agent's usage.
func buildUsageSeries(
	bucket, from, to, tz string, slots []seriesSlot,
) (UsageSeriesResponse, error) {
	type acc struct {
		tokens int
		cost   money.Money
	}
	models := map[string]*acc{}
	agents := map[string]*acc{}
	var total acc
	out := UsageSeriesResponse{
		Bucket: bucket, From: from, To: to, Timezone: tz,
		Buckets: make([]UsageSeriesBucket, 0, len(slots)),
	}
	add := func(a *acc, tokens int, cost money.Money) error {
		var err error
		a.tokens += tokens
		a.cost, err = money.Add(a.cost, cost)
		return err
	}
	for _, slot := range slots {
		b := UsageSeriesBucket{Start: slot.start, Models: []UsageSeriesModel{}}
		var bucketAcc acc
		for _, m := range slot.models {
			tokens := breakdownTokens(m.InputTokens, m.OutputTokens, m.CacheCreationTokens, m.CacheReadTokens)
			b.Models = append(b.Models, UsageSeriesModel{Model: m.ModelName, Tokens: tokens, Cost: dollars(m.Cost)})
			if models[m.ModelName] == nil {
				models[m.ModelName] = &acc{}
			}
			if err := add(models[m.ModelName], tokens, m.Cost); err != nil {
				return UsageSeriesResponse{}, err
			}
			if err := add(&bucketAcc, tokens, m.Cost); err != nil {
				return UsageSeriesResponse{}, err
			}
		}
		for _, a := range slot.agents {
			tokens := breakdownTokens(a.InputTokens, a.OutputTokens, a.CacheCreationTokens, a.CacheReadTokens)
			if agents[a.Agent] == nil {
				agents[a.Agent] = &acc{}
			}
			if err := add(agents[a.Agent], tokens, a.Cost); err != nil {
				return UsageSeriesResponse{}, err
			}
		}
		sort.SliceStable(b.Models, func(i, j int) bool { return b.Models[i].Tokens > b.Models[j].Tokens })
		b.Tokens, b.Cost = bucketAcc.tokens, dollars(bucketAcc.cost)
		if err := add(&total, bucketAcc.tokens, bucketAcc.cost); err != nil {
			return UsageSeriesResponse{}, err
		}
		out.Buckets = append(out.Buckets, b)
	}
	out.Total = UsageSeriesTotal{Tokens: total.tokens, Cost: dollars(total.cost)}
	out.Models = []UsageSeriesModel{}
	for name, a := range models {
		out.Models = append(out.Models, UsageSeriesModel{Model: name, Tokens: a.tokens, Cost: dollars(a.cost)})
	}
	sort.Slice(out.Models, func(i, j int) bool {
		if out.Models[i].Tokens != out.Models[j].Tokens {
			return out.Models[i].Tokens > out.Models[j].Tokens
		}
		return out.Models[i].Model < out.Models[j].Model
	})
	out.Agents = []UsageSeriesAgent{}
	for name, a := range agents {
		out.Agents = append(out.Agents, UsageSeriesAgent{Agent: name, Tokens: a.tokens, Cost: dollars(a.cost)})
	}
	sort.Slice(out.Agents, func(i, j int) bool {
		if out.Agents[i].Tokens != out.Agents[j].Tokens {
			return out.Agents[i].Tokens > out.Agents[j].Tokens
		}
		return out.Agents[i].Agent < out.Agents[j].Agent
	})
	return out, nil
}
