package main

import (
	"context"

	"go.kenn.io/agentsview/internal/planlimits"
	"go.kenn.io/agentsview/internal/poller"
	"go.kenn.io/agentsview/internal/server"
)

const limitsJobName = "limits"

// limitsJob runs the configured limits command on its interval and stores
// the readings. A command that reports a configuration error stops running
// until the daemon restarts.
func limitsJob(svc *planlimits.Service, idle *server.IdleTracker) poller.Job {
	return poller.Job{
		Name:       limitsJobName,
		Interval:   svc.Interval(),
		RunAtStart: true,
		Run: func(ctx context.Context) error {
			done, ok := idle.BeginWork()
			if !ok {
				return nil
			}
			defer done()
			return svc.RunScheduled(ctx)
		},
	}
}
