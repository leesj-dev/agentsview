package planlimits

import (
	"math"
	"time"

	"go.kenn.io/agentsview/internal/db"
)

const (
	// WeeklyWindowSeconds is the shortest window that gets a today delta:
	// six days, so weekly windows qualify and 5-hour windows do not.
	WeeklyWindowSeconds = 6 * 24 * 3600
	// resetSlack is how far resetsAt may move forward between two samples
	// before it counts as a window reset. Sources compute resetsAt from the
	// time of the fetch, so it can wobble by a few seconds without one.
	resetSlack = 5 * time.Minute
)

// TodayDelta returns the percentage points a resource used since dayStart,
// as an integer, from its samples in fetch order. The baseline is the latest
// sample at or before dayStart, or the earliest sample after it when none
// exists. Between two samples usage normally adds max(0, cur-prev); when a
// window reset happened between them (resetsAt moved forward, or used
// dropped) it adds the current usage instead, because the counter restarted
// from zero. It reports false when fewer than two samples exist.
func TodayDelta(samples []db.PlanLimitSample, dayStart time.Time) (int, bool) {
	var points []db.PlanLimitSample
	for _, s := range samples {
		if pct, ok := samplePercent(s); ok {
			s.Used = &pct
			points = append(points, s)
		}
	}
	if len(points) < 2 {
		return 0, false
	}
	start := 0
	for i, s := range points {
		if s.FetchedAt.After(dayStart) {
			break
		}
		start = i
	}
	if start == len(points)-1 {
		return 0, false
	}
	var total float64
	for i := start + 1; i < len(points); i++ {
		prev, cur := points[i-1], points[i]
		if resetBetween(prev, cur) {
			total += *cur.Used
		} else {
			total += math.Max(0, *cur.Used-*prev.Used)
		}
	}
	return int(math.Round(total)), true
}

// samplePercent converts a sample to percentage points: used/limit*100 when
// a limit is known, otherwise used as reported (percent resources report
// used out of 100).
func samplePercent(s db.PlanLimitSample) (float64, bool) {
	if s.Used == nil {
		return 0, false
	}
	if s.Limit != nil && *s.Limit > 0 {
		return *s.Used / *s.Limit * 100, true
	}
	return *s.Used, true
}

func resetBetween(prev, cur db.PlanLimitSample) bool {
	if cur.Used != nil && prev.Used != nil && *cur.Used < *prev.Used {
		return true
	}
	if !prev.ResetsAt.IsZero() && !cur.ResetsAt.IsZero() &&
		cur.ResetsAt.Sub(prev.ResetsAt) > resetSlack {
		return true
	}
	return false
}

// DayStart returns midnight at the start of now's calendar day in loc.
func DayStart(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}
