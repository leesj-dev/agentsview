package postgres

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFullPushBackfillKeysFrozen(t *testing.T) {
	t.Parallel()
	// New PostgreSQL backfills must run as targeted passes in push_backfill.go
	// rather than forcing a full archive push.
	wantLegacy := []string{
		sessionAliasBackfillStateKey,
		sessionProvenanceBackfillStateKey,
		transcriptRevisionBackfillStateKey,
		messageDialogueBackfillStateKey,
		timestampNormalizationBackfillStateKey,
	}
	assert.Equal(t, wantLegacy, fullPushBackfillKeys)
	for key := range targetedBackfillKeys {
		assert.False(t, slices.Contains(fullPushBackfillKeys, key),
			"targeted backfill key %s must not be in fullPushBackfillKeys", key)
	}
}

func TestCanRetireTargetedBackfillRun(t *testing.T) {
	t.Parallel()
	v50Run := fullPushRun{
		Reason: "backfilling external parents",
		Backfills: []string{
			commitLinksBackfillStateKey,
			externalParentBackfillStateKey,
			relationshipProvenanceBackfillStateKey,
		},
	}
	tests := []struct {
		name          string
		run           fullPushRun
		full          bool
		requestedFull bool
		filtered      bool
		lastPush      string
		boundary      string
		want          bool
	}{
		{
			name:     "unfiltered 0.50 backfill run with watermark",
			run:      v50Run,
			lastPush: "2026-12-01T00:00:00Z",
			want:     true,
		},
		{
			name:     "unfiltered commit links only run",
			run:      fullPushRun{Reason: "backfilling commit links", Backfills: []string{commitLinksBackfillStateKey}},
			lastPush: "2026-12-01T00:00:00Z",
			want:     true,
		},
		{
			name:     "filtered run cannot retire because watermark was cleared",
			run:      v50Run,
			filtered: true,
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
		{
			name:          "explicit --full keeps full push",
			run:           v50Run,
			requestedFull: true,
			lastPush:      "2026-12-01T00:00:00Z",
			want:          false,
		},
		{
			name:     "already promoted to full",
			run:      v50Run,
			full:     true,
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
		{
			name: "missing watermark and boundary",
			run:  v50Run,
			want: false,
		},
		{
			name:     "requested full push reason",
			run:      fullPushRun{Reason: "requested", Backfills: v50Run.Backfills},
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
		{
			name:     "PG reset reason",
			run:      fullPushRun{Reason: "PG push marker missing", Backfills: v50Run.Backfills},
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
		{
			name: "includes legacy full-push backfill key",
			run: fullPushRun{
				Reason: "backfilling external parents",
				Backfills: []string{
					externalParentBackfillStateKey,
					sessionAliasBackfillStateKey,
				},
			},
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
		{
			name:     "empty backfills list",
			run:      fullPushRun{Reason: "backfilling external parents"},
			lastPush: "2026-12-01T00:00:00Z",
			want:     false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, canRetireTargetedBackfillRun(
				tt.run, tt.full, tt.requestedFull, tt.filtered, tt.lastPush, tt.boundary,
			))
		})
	}
}
