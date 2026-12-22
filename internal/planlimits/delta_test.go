package planlimits

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/db"
)

func TestTodayDelta(t *testing.T) {
	midnight := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	reset1 := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	reset2 := reset1.Add(7 * 24 * time.Hour)
	at := func(h, m int) time.Time {
		return midnight.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	sample := func(when time.Time, used float64, resets time.Time) db.PlanLimitSample {
		return db.PlanLimitSample{
			FetchedAt: when, Used: &used, ResetsAt: resets, WindowSeconds: 604800,
		}
	}
	tests := []struct {
		name    string
		samples []db.PlanLimitSample
		want    int
		wantOK  bool
	}{
		{
			name: "baseline is the latest sample before midnight",
			samples: []db.PlanLimitSample{
				sample(at(-5, 0), 10, reset1), sample(at(-1, 0), 20, reset1),
				sample(at(9, 0), 25, reset1), sample(at(18, 0), 31, reset1),
			},
			want: 11, wantOK: true,
		},
		{
			name: "a sample exactly at midnight is the baseline",
			samples: []db.PlanLimitSample{
				sample(at(0, 0), 20, reset1), sample(at(12, 0), 24, reset1),
			},
			want: 4, wantOK: true,
		},
		{
			name: "no baseline starts from the earliest sample today",
			samples: []db.PlanLimitSample{
				sample(at(8, 0), 40, reset1), sample(at(12, 0), 43, reset1), sample(at(20, 0), 50, reset1),
			},
			want: 10, wantOK: true,
		},
		{
			name: "a lone sample today has no delta",
			samples: []db.PlanLimitSample{
				sample(at(8, 0), 40, reset1),
			},
			wantOK: false,
		},
		{
			name: "only a sample before midnight has no delta",
			samples: []db.PlanLimitSample{
				sample(at(-3, 0), 40, reset1), sample(at(-1, 0), 41, reset1),
			},
			wantOK: false,
		},
		{
			name: "mid-day reset: resetsAt moves forward and usage restarts",
			samples: []db.PlanLimitSample{
				sample(at(-1, 0), 80, reset1), sample(at(6, 0), 90, reset1),
				// The 20 points used before the reset belong to the window
				// that ended.
				sample(at(10, 0), 100, reset1), sample(at(14, 0), 4, reset2), sample(at(20, 0), 9, reset2),
			},
			want: 9, wantOK: true,
		},
		{
			name: "usage before today's reset never lifts the delta above the reading",
			samples: []db.PlanLimitSample{
				sample(at(-1, 0), 98, reset1), sample(at(1, 0), 99, reset1),
				sample(at(3, 0), 0, reset2), sample(at(19, 0), 7, reset2),
			},
			want: 7, wantOK: true,
		},
		{
			name: "a dip that recovers is not counted twice",
			samples: []db.PlanLimitSample{
				sample(at(-1, 0), 0, reset1), sample(at(8, 0), 7, reset1),
				sample(at(9, 0), 6, reset1), sample(at(10, 0), 7, reset1),
			},
			want: 7, wantOK: true,
		},
		{
			name: "reset detected from a drop in used alone",
			samples: []db.PlanLimitSample{
				sample(at(-1, 0), 60, time.Time{}), sample(at(8, 0), 70, time.Time{}),
				sample(at(16, 0), 2, time.Time{}),
			},
			want: 2, wantOK: true,
		},
		{
			name: "resetsAt wobble is not a reset",
			samples: []db.PlanLimitSample{
				sample(at(-1, 0), 50, reset1), sample(at(8, 0), 53, reset1.Add(2*time.Second)),
			},
			want: 3, wantOK: true,
		},
		{
			name: "used dip without resetsAt moving is not a reset",
			samples: []db.PlanLimitSample{
				sample(at(8, 0), 47.21, reset1),
				sample(at(12, 0), 62.35, reset1),
				sample(at(12, 5), 61.74, reset1),
			},
			want: 15, wantOK: true,
		},
		{
			name: "a limit other than 100 is converted to percentage points",
			samples: func() []db.PlanLimitSample {
				limit := 200.0
				a, b := sample(at(-1, 0), 20, reset1), sample(at(8, 0), 40, reset1)
				a.Limit, b.Limit = &limit, &limit
				return []db.PlanLimitSample{a, b}
			}(),
			want: 10, wantOK: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := TodayDelta(tt.samples, midnight)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

func TestDayStartUsesRequestTimezone(t *testing.T) {
	seoul, err := time.LoadLocation("Asia/Seoul")
	require.NoError(t, err)
	now := time.Date(2026, 12, 10, 16, 30, 0, 0, time.UTC) // 01:30 on the 11th in Seoul
	got := DayStart(now, seoul)
	assert.True(t, got.Equal(time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)))
}
