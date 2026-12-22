package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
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
	s.get(group, "/limits/history", "Get a plan limit's history", s.humaGetLimitHistory)
	// A refresh may run an optional refresh command and then the limits
	// command, so it outlives the normal write limit.
	s.postLong(group, "/limits/refresh", "Refresh plan limits", s.humaRefreshLimits)
	// A switch may quit and reopen a desktop app around the change.
	s.postLong(group, "/limits/switch", "Switch a coding agent's account", s.humaSwitchLimitsAccount)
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
	SignIn       *LimitsSignIn                        `json:"sign_in,omitempty" doc:"Set when the optional switch command reports this account"`
}

// LimitsSignIn tells whether the coding agent this account belongs to
// (Claude Code, Codex) is signed in to it on the machine that runs the
// switch command, and whether it can be switched to it.
type LimitsSignIn struct {
	Active     bool `json:"active" doc:"The agent is signed in to this account now"`
	Switchable bool `json:"switchable" doc:"The agent can be switched to this account"`
}

type limitsSwitchInput struct {
	Timezone string `query:"timezone" doc:"IANA timezone name; midnight in it starts the day for today_delta"`
	Body     struct {
		AccountID string `json:"account_id" minLength:"1" maxLength:"200" doc:"The limits account to sign its coding agent in to"`
	}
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
		if a.SignIn != nil {
			out.SignIn = &LimitsSignIn{Active: a.SignIn.Active, Switchable: a.SignIn.Switchable}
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

type limitHistoryInput struct {
	AccountID string `query:"account_id" required:"true" minLength:"1" maxLength:"200" doc:"Limits account"`
	Resource  string `query:"resource" required:"true" minLength:"1" maxLength:"200" doc:"Consumption resource key, such as weekly"`
	Timezone  string `query:"timezone" doc:"IANA timezone name the slots align to"`
	Usage     bool   `query:"usage" doc:"Also read the tokens and estimated cost behind the readings; slower, since it scans messages"`
}

// LimitHistoryUsage is the usage AgentsView recorded for part of a window.
type LimitHistoryUsage struct {
	Tokens int     `json:"tokens" doc:"Input, output, cache write and cache read tokens"`
	Cost   float64 `json:"cost" doc:"Estimated cost in US dollars"`
}

// LimitHistorySlot is one slot of the range. A slot in which nothing was
// fetched has no percent.
type LimitHistorySlot struct {
	Start   time.Time          `json:"start"`
	End     time.Time          `json:"end"`
	Percent *float64           `json:"percent,omitempty" doc:"Percent used at the slot's last reading"`
	Usage   *LimitHistoryUsage `json:"usage,omitempty" doc:"Usage from the start of the window to the slot's last reading"`
}

// LimitHistoryWindow is one limit window with a reading in the range.
type LimitHistoryWindow struct {
	Start    *time.Time         `json:"start,omitempty" doc:"Absent when the source reported no reset time"`
	ResetsAt *time.Time         `json:"resets_at,omitempty"`
	ReadAt   time.Time          `json:"read_at" doc:"Time of the window's last reading"`
	Percent  float64            `json:"percent" doc:"Percent used at the window's last reading"`
	Current  bool               `json:"current"`
	Usage    *LimitHistoryUsage `json:"usage,omitempty" doc:"Usage from the start of the window to its last reading"`
}

// LimitHistoryResponse is the stored readings of one resource: 28 days in
// half-day slots for windows of six days or longer, 48 hours in hourly slots
// for shorter ones.
type LimitHistoryResponse struct {
	WindowSeconds int64                `json:"window_seconds"`
	Usage         string               `json:"usage" enum:"included,available,multiple_accounts,unsupported" doc:"Whether tokens and cost are included, or why they cannot be"`
	Slots         []LimitHistorySlot   `json:"slots"`
	Windows       []LimitHistoryWindow `json:"windows"`
}

func limitHistoryUsage(a *planlimits.Amount) *LimitHistoryUsage {
	if a == nil {
		return nil
	}
	return &LimitHistoryUsage{Tokens: a.Tokens, Cost: dollars(a.Cost)}
}

func (s *Server) humaGetLimitHistory(
	ctx context.Context, in *limitHistoryInput,
) (*jsonOutput[LimitHistoryResponse], error) {
	loc, err := s.limitsLocation(in.Timezone)
	if err != nil {
		return nil, err
	}
	svc := s.limitsService()
	if svc == nil || !svc.Enabled() {
		return nil, apiError(http.StatusNotFound, "plan limits are off")
	}
	h, err := svc.History(ctx, in.AccountID, in.Resource, loc, in.Usage)
	if err != nil {
		if handled := handleHumaContextError(err); handled != nil {
			return nil, handled
		}
		return nil, internalError("plan limit history error", err)
	}
	body := LimitHistoryResponse{
		WindowSeconds: h.WindowSeconds, Usage: h.Usage,
		Slots:   make([]LimitHistorySlot, 0, len(h.Slots)),
		Windows: make([]LimitHistoryWindow, 0, len(h.Windows)),
	}
	for _, slot := range h.Slots {
		body.Slots = append(body.Slots, LimitHistorySlot{
			Start: slot.Start, End: slot.End, Percent: slot.Percent,
			Usage: limitHistoryUsage(slot.Usage),
		})
	}
	for _, w := range h.Windows {
		out := LimitHistoryWindow{
			ReadAt: w.ReadAt.In(loc), Percent: w.Percent, Current: w.Current,
			Usage: limitHistoryUsage(w.Usage),
		}
		if !w.Start.IsZero() {
			out.Start = new(w.Start.In(loc))
		}
		if !w.ResetsAt.IsZero() {
			out.ResetsAt = new(w.ResetsAt.In(loc))
		}
		body.Windows = append(body.Windows, out)
	}
	return &jsonOutput[LimitHistoryResponse]{Body: body}, nil
}

func (s *Server) humaRefreshLimits(
	ctx context.Context, in *limitsInput,
) (*jsonOutput[LimitsResponse], error) {
	loc, err := s.limitsLocation(in.Timezone)
	if err != nil {
		return nil, err
	}
	if svc := s.limitsService(); svc != nil && svc.Enabled() {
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

func (s *Server) humaSwitchLimitsAccount(
	ctx context.Context, in *limitsSwitchInput,
) (*jsonOutput[LimitsResponse], error) {
	loc, err := s.limitsLocation(in.Timezone)
	if err != nil {
		return nil, err
	}
	svc := s.limitsService()
	if svc == nil {
		return nil, apiError(http.StatusNotFound, planlimits.ErrSwitchOff.Error())
	}
	if err := svc.Switch(ctx, in.Body.AccountID); err != nil {
		if refused, ok := errors.AsType[*planlimits.SwitchRefusedError](err); ok {
			return nil, apiError(http.StatusUnprocessableEntity, refused.Message)
		}
		switch {
		case errors.Is(err, planlimits.ErrSwitchOff):
			return nil, apiError(http.StatusNotFound, err.Error())
		case errors.Is(err, planlimits.ErrSwitchBusy):
			return nil, apiError(http.StatusConflict, err.Error())
		}
		if handled := handleHumaContextError(err); handled != nil {
			return nil, handled
		}
		return nil, apiError(http.StatusBadGateway, err.Error())
	}
	return s.limitsBody(ctx, loc)
}
