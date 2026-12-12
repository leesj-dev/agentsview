package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/planlimits"
	"go.kenn.io/agentsview/internal/timeutil"
)

// WithPlanLimits shares the plan-limits service with the composition root,
// which schedules its job. Without it the limits routes report the feature
// as off.
func WithPlanLimits(svc *planlimits.Service) Option {
	return func(s *Server) { s.planLimits = svc }
}

func (s *Server) registerLimitsRoutes() {
	group := huma.NewGroup(s.api, "/api/v1")
	configureRouteGroup(group, "Limits")
	s.get(group, "/limits", "Get plan limits", s.humaGetLimits)
	// A refresh may run an optional refresh command and then the limits
	// command, so it outlives the normal write limit.
	s.postLong(group, "/limits/refresh", "Refresh plan limits", s.humaRefreshLimits)
}

type limitsInput struct {
	Timezone string `query:"timezone" doc:"IANA timezone name; midnight in it starts the day for today_delta"`
}

// LimitsSource reports whether the limits command is configured and what its
// last run did.
type LimitsSource struct {
	Enabled   bool       `json:"enabled"`
	LastRunAt *time.Time `json:"last_run_at,omitempty" doc:"When the limits command last ran"`
	Outcome   string     `json:"outcome" enum:"off,ok,no_data,config_error,failed,unknown_schema" doc:"Result of the last run"`
	Message   string     `json:"message" doc:"Short explanation for an outcome other than ok"`
	Schema    string     `json:"schema" doc:"Schema the command last printed"`
	// Refreshing is true while a manual refresh is running.
	Refreshing   bool   `json:"refreshing"`
	RefreshError string `json:"refresh_error,omitempty" doc:"Last failure of the optional refresh command; it never fails a refresh"`
}

// LimitsAccount is the latest reading of one provider account. Resources
// pass through as the limits command printed them; consumption resources
// whose window is at least six days also carry today_delta.
type LimitsAccount struct {
	AccountID    string                               `json:"account_id"`
	ProviderKind string                               `json:"provider_kind"`
	DisplayName  string                               `json:"display_name"`
	Plan         string                               `json:"plan,omitempty"`
	FetchedAt    time.Time                            `json:"fetched_at"`
	ExpiresAt    *time.Time                           `json:"expires_at,omitempty"`
	Stale        bool                                 `json:"stale" doc:"Recomputed at read time from expires_at"`
	ObservedAt   time.Time                            `json:"observed_at" doc:"When AgentsView last saw this account in the command output"`
	Resources    map[string]map[string]jsontext.Value `json:"resources"`
}

// LimitsResponse is the body of the limits routes.
type LimitsResponse struct {
	Source   LimitsSource    `json:"source"`
	Accounts []LimitsAccount `json:"accounts"`
}

func (s *Server) limitsLocation(name string) (*time.Location, error) {
	if name == "" {
		return timeutil.LocalLocation(), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "invalid timezone: "+name)
	}
	return loc, nil
}

// limitsService returns the service only on a local SQLite archive; mirror
// backends hold no limits readings.
func (s *Server) limitsService() *planlimits.Service {
	if _, local := s.db.(*db.DB); !local {
		return nil
	}
	return s.planLimits
}

func (s *Server) limitsBody(
	ctx context.Context, loc *time.Location,
) (*jsonOutput[LimitsResponse], error) {
	snap, err := s.limitsService().Snapshot(ctx, loc)
	if err != nil {
		if handled := handleHumaContextError(err); handled != nil {
			return nil, handled
		}
		return nil, internalError("plan limits error", err)
	}
	body := LimitsResponse{
		Source: LimitsSource{
			Enabled: snap.Source.Enabled, Outcome: snap.Source.Outcome,
			Message: snap.Source.Message, Schema: snap.Source.Schema,
			Refreshing: snap.Source.Refreshing, RefreshError: snap.Source.RefreshError,
		},
		Accounts: make([]LimitsAccount, 0, len(snap.Accounts)),
	}
	if !snap.Source.LastRunAt.IsZero() {
		t := snap.Source.LastRunAt
		body.Source.LastRunAt = &t
	}
	for _, a := range snap.Accounts {
		out := LimitsAccount{
			AccountID: a.AccountID, ProviderKind: a.ProviderKind,
			DisplayName: a.DisplayName, Plan: a.Plan, FetchedAt: a.FetchedAt,
			Stale: a.Stale, ObservedAt: a.ObservedAt, Resources: a.Resources,
		}
		if !a.ExpiresAt.IsZero() {
			t := a.ExpiresAt
			out.ExpiresAt = &t
		}
		body.Accounts = append(body.Accounts, out)
	}
	return &jsonOutput[LimitsResponse]{Body: body}, nil
}

func (s *Server) humaGetLimits(
	ctx context.Context, in *limitsInput,
) (*jsonOutput[LimitsResponse], error) {
	loc, err := s.limitsLocation(in.Timezone)
	if err != nil {
		return nil, err
	}
	return s.limitsBody(ctx, loc)
}

func (s *Server) humaRefreshLimits(
	ctx context.Context, in *limitsInput,
) (*jsonOutput[LimitsResponse], error) {
	loc, err := s.limitsLocation(in.Timezone)
	if err != nil {
		return nil, err
	}
	if svc := s.limitsService(); svc.Enabled() {
		if err := svc.Refresh(ctx); err != nil {
			if handled := handleHumaContextError(err); handled != nil {
				return nil, handled
			}
			// A failed limits run is already in the source status; the body
			// reports it.
		}
	}
	return s.limitsBody(ctx, loc)
}
