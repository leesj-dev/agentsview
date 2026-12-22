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

// TodayDelta returns how many percentage points of the current window were
// used since dayStart, as an integer, from the resource's samples in fetch
// order. The baseline is the latest sample at or before dayStart, or the
// earliest sample after it when none exists. A window reset after the
// baseline moves the baseline to zero, so points used today in the window
// that ended are left out and the delta never exceeds the current reading.
// It reports false when fewer than two samples exist.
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
	base := *points[start].Used
	for i := start + 1; i < len(points); i++ {
		if resetBetween(points[i-1], points[i]) {
			base = 0
		}
	}
	last := *points[len(points)-1].Used
	return int(math.Round(math.Max(0, last-base))), true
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
	if !prev.ResetsAt.IsZero() && !cur.ResetsAt.IsZero() {
		return cur.ResetsAt.Sub(prev.ResetsAt) > resetSlack
	}
	return cur.Used != nil && prev.Used != nil && *cur.Used < *prev.Used
}

// DayStart returns midnight at the start of now's calendar day in loc.
func DayStart(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}
