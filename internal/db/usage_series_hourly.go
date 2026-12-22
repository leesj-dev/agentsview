package db

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"go.kenn.io/agentsview/internal/activity"
	"go.kenn.io/agentsview/internal/export"
	"go.kenn.io/agentsview/internal/money"
)

// MaxUsageSeriesHourlyHours bounds the hour slots one hourly read may span.
const MaxUsageSeriesHourlyHours = 7 * 24

// UsageSeriesHourlyEntry is one clock hour of usage in the filter's timezone, split
// by model and by agent with the same token and cost definitions as daily
// usage.
type UsageSeriesHourlyEntry struct {
	Start           time.Time
	ModelBreakdowns []ModelBreakdown
	AgentBreakdowns []AgentBreakdown
}

// UsageSeriesHourlyResult has one entry per hour from the start of f.From through
// the end of f.To, including hours with no usage.
type UsageSeriesHourlyResult struct {
	Hours []UsageSeriesHourlyEntry
}

// UsageSeriesHourSlots returns the start of every hour from local midnight on from
// through the end of to, in loc. A daylight-saving day has 23 or 25 slots.
func UsageSeriesHourSlots(from, to string, loc *time.Location) ([]time.Time, error) {
	first, err := time.ParseInLocation("2006-01-02", from, loc)
	if err != nil {
		return nil, fmt.Errorf("invalid from date: %w", err)
	}
	last, err := time.ParseInLocation("2006-01-02", to, loc)
	if err != nil {
		return nil, fmt.Errorf("invalid to date: %w", err)
	}
	end := last.AddDate(0, 0, 1)
	n := int(end.Sub(first) / time.Hour)
	if n <= 0 || n > MaxUsageSeriesHourlyHours+1 {
		return nil, fmt.Errorf("hourly usage spans %d hours; the limit is %d", n, MaxUsageSeriesHourlyHours)
	}
	slots := make([]time.Time, n)
	for i := range slots {
		slots[i] = first.Add(time.Duration(i) * time.Hour).In(loc)
	}
	return slots, nil
}

// GetUsageSeriesHourly buckets usage rows by clock hour. It reads the same rows,
// deduplicates, prices and allocates authoritative session costs exactly as
// getDailyUsageLegacy does, then groups by hour instead of by date. It reads
// message rows directly, so callers keep ranges to a few days; daily and
// longer views use GetDailyUsage and its rollups.
func (db *DB) GetUsageSeriesHourly(
	ctx context.Context, f UsageFilter,
) (UsageSeriesHourlyResult, error) {
	slots, err := UsageSeriesHourSlots(f.From, f.To, f.Location())
	if err != nil {
		return UsageSeriesHourlyResult{}, err
	}
	first := slots[0]
	hours, err := db.usageBreakdownsBySlot(ctx, f, len(slots), func(t time.Time) (int, bool) {
		if t.Before(first) {
			return 0, false
		}
		idx := int(t.Sub(first) / time.Hour)
		return idx, idx < len(slots)
	})
	if err != nil {
		return UsageSeriesHourlyResult{}, err
	}
	for i, start := range slots {
		hours[i].Start = start
	}
	return UsageSeriesHourlyResult{Hours: hours}, nil
}

// UsageRange is a half-open time range [Start, End).
type UsageRange struct{ Start, End time.Time }

// GetUsageForRanges returns one entry per range, in order, with the usage
// that falls in it. Ranges must be sorted and must not overlap. The filter's
// dates and timezone are replaced by the span of the ranges. Like
// GetUsageSeriesHourly it reads message rows directly under the bulk lane.
func (db *DB) GetUsageForRanges(
	ctx context.Context, f UsageFilter, ranges []UsageRange,
) ([]UsageSeriesHourlyEntry, error) {
	if len(ranges) == 0 {
		return nil, nil
	}
	f.Timezone = "UTC"
	f.From = ranges[0].Start.UTC().Format("2006-01-02")
	f.To = ranges[len(ranges)-1].End.UTC().Format("2006-01-02")
	out, err := db.usageBreakdownsBySlot(ctx, f, len(ranges), func(t time.Time) (int, bool) {
		idx := sort.Search(len(ranges), func(i int) bool { return ranges[i].End.After(t) })
		return idx, idx < len(ranges) && !t.Before(ranges[idx].Start)
	})
	if err != nil {
		return nil, err
	}
	for i, r := range ranges {
		out[i].Start = r.Start
	}
	return out, nil
}

// usageBreakdownsBySlot reads the filter's usage rows and groups them into n
// slots. slotOf maps a row's time to its slot and reports false for a row
// outside every slot. The returned entries have no Start.
func (db *DB) usageBreakdownsBySlot(
	ctx context.Context, f UsageFilter, n int, slotOf func(time.Time) (int, bool),
) ([]UsageSeriesHourlyEntry, error) {
	loc := f.Location()
	release, err := db.acquireBulkRead(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	pricing, err := db.loadPricingMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading pricing: %w", err)
	}
	rateResolver := export.NewPricingResolver(pricing)

	bounds := usageBoundsForFilter(f)
	query, rowsArgs := dailyUsageRowsSQLForBounds(
		f, bounds, db.hasCursorUsageTable(ctx))
	query, args := snapshotRankedDailyUsageRowsSQL(query, rowsArgs, f, bounds)
	query = dailyUsageRowSelectFromSnapshotRowsWithBreakdowns(query, true, false)
	query += ` ORDER BY u.ts ASC, u.session_id ASC,
		COALESCE(u.message_ordinal, -1) ASC`

	rows, err := db.getReader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying hourly usage: %w", err)
	}
	defer rows.Close()

	type tokens struct {
		input, output, cacheCr, cacheRd int
		cost                            money.Money
	}
	type sessionCost struct {
		estimated     map[usageCostAllocationKey]money.Money
		authoritative *money.Money
	}
	accum := make(map[usageCostAllocationKey]*tokens)
	sessionCosts := make(map[string]sessionCost)
	useAuthoritativeCost := !f.HasModelFilter()
	seen := make(map[activity.UsageDedupToken]struct{})

	for rows.Next() {
		r, scanErr := scanDailyUsageRowWithBreakdowns(rows, true, false)
		if scanErr != nil {
			return nil, fmt.Errorf("scanning hourly usage row: %w", scanErr)
		}
		t, ok := LocalTime(r.ts, loc)
		if !ok {
			continue
		}
		idx, ok := slotOf(t)
		if !ok {
			continue
		}
		// Dedup after the range check, as the daily path does, so rows
		// pulled in by the timezone padding never shadow in-range ones.
		if !activity.KeepSessionUsageRow(seen, r.UsageIdentity()) {
			continue
		}
		inTok, outTok, crTok, rdTok, cost, _, priceErr := dailyUsageAmounts(r, rateResolver)
		if priceErr != nil {
			return nil, priceErr
		}
		key := usageCostAllocationKey{
			date: fmt.Sprintf("%05d", idx), project: r.project,
			agent: r.agent, machine: r.machine, model: r.model,
			providerID: r.providerID,
		}
		b := accum[key]
		if b == nil {
			b = &tokens{}
			accum[key] = b
		}
		b.input += inTok
		b.output += outTok
		b.cacheCr += crTok
		b.cacheRd += rdTok

		sc := sessionCosts[r.sessionID]
		if sc.estimated == nil {
			sc.estimated = make(map[usageCostAllocationKey]money.Money)
		}
		sc.estimated[key], priceErr = money.Add(sc.estimated[key], cost)
		if priceErr != nil {
			return nil, fmt.Errorf("summing hourly usage session cost: %w", priceErr)
		}
		if useAuthoritativeCost &&
			r.costSource == CopilotReportedCostSource && r.cost.Valid {
			v := money.Money{Microdollars: r.cost.Int64}
			sc.authoritative = &v
			rateResolver.RecordUnattributedReported()
		}
		sessionCosts[r.sessionID] = sc
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating hourly usage rows: %w", err)
	}

	sessionIDs := make([]string, 0, len(sessionCosts))
	for id := range sessionCosts {
		sessionIDs = append(sessionIDs, id)
	}
	sort.Strings(sessionIDs)
	for _, id := range sessionIDs {
		sc := sessionCosts[id]
		costs := sc.estimated
		if sc.authoritative != nil {
			costs = allocateUsageCostByKey(*sc.authoritative, sc.estimated)
		}
		for key, cost := range costs {
			b := accum[key]
			if b == nil {
				b = &tokens{}
				accum[key] = b
			}
			if b.cost, err = money.Add(b.cost, cost); err != nil {
				return nil, fmt.Errorf("summing hourly usage cost: %w", err)
			}
		}
	}

	type models struct {
		byModel map[string]*ModelBreakdown
		byAgent map[string]*AgentBreakdown
	}
	perHour := make([]models, n)
	for key, b := range accum {
		idx, convErr := strconv.Atoi(key.date)
		if convErr != nil || idx < 0 || idx >= n {
			continue
		}
		h := &perHour[idx]
		if h.byModel == nil {
			h.byModel = map[string]*ModelBreakdown{}
			h.byAgent = map[string]*AgentBreakdown{}
		}
		m := h.byModel[key.model]
		if m == nil {
			m = &ModelBreakdown{ModelName: key.model}
			h.byModel[key.model] = m
		}
		a := h.byAgent[key.agent]
		if a == nil {
			a = &AgentBreakdown{Agent: key.agent}
			h.byAgent[key.agent] = a
		}
		m.InputTokens += b.input
		m.OutputTokens += b.output
		m.CacheCreationTokens += b.cacheCr
		m.CacheReadTokens += b.cacheRd
		a.InputTokens += b.input
		a.OutputTokens += b.output
		a.CacheCreationTokens += b.cacheCr
		a.CacheReadTokens += b.cacheRd
		if m.Cost, err = money.Add(m.Cost, b.cost); err != nil {
			return nil, fmt.Errorf("summing hourly model cost: %w", err)
		}
		if a.Cost, err = money.Add(a.Cost, b.cost); err != nil {
			return nil, fmt.Errorf("summing hourly agent cost: %w", err)
		}
	}

	out := make([]UsageSeriesHourlyEntry, n)
	for i := range out {
		entry := &out[i]
		for _, m := range perHour[i].byModel {
			entry.ModelBreakdowns = append(entry.ModelBreakdowns, *m)
		}
		for _, a := range perHour[i].byAgent {
			entry.AgentBreakdowns = append(entry.AgentBreakdowns, *a)
		}
		sort.Slice(entry.ModelBreakdowns, func(a, b int) bool {
			return entry.ModelBreakdowns[a].ModelName < entry.ModelBreakdowns[b].ModelName
		})
		sort.Slice(entry.AgentBreakdowns, func(a, b int) bool {
			return entry.AgentBreakdowns[a].Agent < entry.AgentBreakdowns[b].Agent
		})
	}
	return out, nil
}
