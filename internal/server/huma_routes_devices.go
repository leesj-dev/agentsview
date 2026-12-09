package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/sync/errgroup"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/parser"
	"go.kenn.io/agentsview/internal/remotesource"
	"go.kenn.io/agentsview/internal/remotesync"
)

func (s *Server) registerDeviceRoutes() {
	group := huma.NewGroup(s.api, "/api/v1/settings")
	configureRouteGroup(group, "Settings")

	s.get(group, "/devices", "List devices and remote hosts", s.humaListDevices)
	s.put(group, "/devices/{id}/label", "Update device display label", s.humaUpdateDeviceLabel)
	s.post(group, "/remote-hosts", "Add remote host", s.humaCreateRemoteHost)
	s.put(group, "/remote-hosts/{host}", "Update remote host", s.humaUpdateRemoteHost)
	s.deleteRoute(group, "/remote-hosts/{host}", "Delete remote host", s.humaDeleteRemoteHost)
	s.post(group, "/remote-hosts/test", "Test remote host connection", s.humaTestRemoteHost)
}

type remoteHostConfigView struct {
	Host        string `json:"host"`
	Transport   string `json:"transport" enum:"http,ssh"`
	URL         string `json:"url,omitempty"`
	HasToken    bool   `json:"has_token"`
	Destination string `json:"destination,omitempty"`
	Interval    string `json:"interval,omitempty"`
}

type deviceEntry struct {
	ID         string                `json:"id" doc:"Stable machine identity"`
	Label      string                `json:"label" doc:"Display label shown across the UI"`
	IsLocal    bool                  `json:"is_local" doc:"True for this AgentsView installation"`
	Hostname   string                `json:"hostname,omitempty" doc:"Default OS hostname for the local installation"`
	RemoteHost *remoteHostConfigView `json:"remote_host,omitempty"`
	LastSync   string                `json:"last_sync,omitempty"`
	LastError  string                `json:"last_error,omitempty"`
}

type devicesResponse struct {
	Devices       []deviceEntry `json:"devices"`
	ReadOnly      bool          `json:"read_only"`
	LocalEditable bool          `json:"local_editable"`
}

type deviceLabelUpdateInput struct {
	ID   string `path:"id" required:"true"`
	Body struct {
		Label string `json:"label"`
	}
}

type remoteHostSpec struct {
	Host        string  `json:"host,omitempty"`
	Label       *string `json:"label,omitempty"`
	Transport   string  `json:"transport" enum:"http,ssh"`
	URL         string  `json:"url,omitempty"`
	Token       *string `json:"token,omitempty"`
	Destination string  `json:"destination,omitempty"`
	Interval    string  `json:"interval,omitempty"`
}

type remoteHostBodyInput struct {
	Body remoteHostSpec
}

type remoteHostUpdateInput struct {
	Host string `path:"host" required:"true"`
	Body remoteHostSpec
}

type remoteHostPathInput struct {
	Host string `path:"host" required:"true"`
}

type remoteHostTestResponse struct {
	OK         bool   `json:"ok"`
	AgentCount int    `json:"agent_count,omitempty"`
	Error      string `json:"error,omitempty"`
}

const remoteHostTestTimeout = 30 * time.Second

var testRemoteHostSource = func(
	ctx context.Context,
	rh config.RemoteHost,
	opts remotesource.Options,
) (remotesync.TargetSet, error) {
	source, err := remotesource.For(rh, opts)
	if err != nil {
		return remotesync.TargetSet{}, err
	}
	return source.Targets(ctx)
}

func (s *Server) requireEditableLocalDevices() (*db.DB, error) {
	if s.db.ReadOnly() {
		return nil, apiError(http.StatusNotImplemented, "devices cannot be modified in read-only mode")
	}
	local, ok := s.db.(*db.DB)
	if !ok {
		return nil, apiError(http.StatusNotImplemented, "devices cannot be modified in remote archive mode")
	}
	return local, nil
}

func (s *Server) localDeviceIDLocked() string {
	if id := strings.TrimSpace(s.cfg.InstallationID); id != "" {
		return id
	}
	return "local"
}

func saveNonLocalLabel(ctx context.Context, local *db.DB, id, rawLabel string) error {
	label := strings.TrimSpace(rawLabel)
	if label == "" || label == id {
		return local.DeleteSyncState(ctx, db.MachineLabelKeyPrefix+id)
	}
	return local.SetSyncState(ctx, db.MachineLabelKeyPrefix+id, label)
}

func (s *Server) mutateRemoteHosts(
	mutate func(current []config.RemoteHost) ([]config.RemoteHost, error),
) error {
	s.settingsApplyMu.Lock()
	defer s.settingsApplyMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	next, err := mutate(slices.Clone(s.cfg.RemoteHosts))
	if err != nil {
		return err
	}
	if err := (config.Config{RemoteHosts: next}).ValidateRemoteHosts(); err != nil {
		return apiError(http.StatusBadRequest, err.Error())
	}
	if err := s.cfg.SaveRemoteHosts(next); err != nil {
		return internalError("save remote hosts", err)
	}
	return nil
}

func (spec remoteHostSpec) toConfig(host, fallbackToken string) (config.RemoteHost, error) {
	var interval time.Duration
	if raw := strings.TrimSpace(spec.Interval); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 0 {
			return config.RemoteHost{}, apiError(http.StatusBadRequest, "interval must be a non-negative duration (e.g. 5m, 15m)")
		}
		interval = d
	}
	transport := config.RemoteTransport(strings.TrimSpace(spec.Transport))
	if transport == "" {
		transport = config.RemoteTransportHTTP
	}
	rh := config.RemoteHost{
		Host:      strings.TrimSpace(host),
		Transport: transport,
		Interval:  interval,
	}
	switch transport {
	case config.RemoteTransportSSH:
		rh.Destination = strings.TrimSpace(spec.Destination)
	case config.RemoteTransportHTTP:
		rh.URL = strings.TrimSpace(spec.URL)
		token := fallbackToken
		if spec.Token != nil {
			if trimmed := strings.TrimSpace(*spec.Token); trimmed != "" {
				token = trimmed
			}
		}
		rh.Token = token
	default:
		return config.RemoteHost{}, apiError(http.StatusBadRequest, fmt.Sprintf("invalid transport %q; use http or ssh", spec.Transport))
	}
	return rh, nil
}

func (s *Server) humaListDevices(
	ctx context.Context,
	_ *emptyInput,
) (*jsonOutput[devicesResponse], error) {
	local, isLocalDB := s.db.(*db.DB)

	s.mu.RLock()
	localID := s.localDeviceIDLocked()
	localName := strings.TrimSpace(s.cfg.LocalMachineName)
	configuredHosts := slices.Clone(s.cfg.RemoteHosts)
	s.mu.RUnlock()

	var (
		labels, aliases map[string]string
		machines        []string
		statuses        map[string]db.RemoteSyncStatus
	)
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) { labels, err = s.db.GetMachineLabels(groupCtx); return })
	group.Go(func() (err error) { aliases, err = s.machineAliases(groupCtx); return })
	group.Go(func() (err error) { machines, err = s.db.GetMachines(groupCtx, false, false); return })
	if isLocalDB && len(configuredHosts) > 0 {
		group.Go(func() (err error) { statuses, err = local.RemoteSyncStatuses(groupCtx); return })
	}
	if err := group.Wait(); err != nil {
		return nil, serverError(err)
	}

	hostname, _ := os.Hostname()
	devices := make([]deviceEntry, 0, 1+len(configuredHosts)+len(machines))
	seen := make(map[string]bool)

	if isLocalDB {
		label := firstNonEmpty(labels[localID], localName, hostname, localID)
		devices = append(devices, deviceEntry{
			ID:       localID,
			Label:    label,
			IsLocal:  true,
			Hostname: hostname,
		})
		seen[localID] = true
		seen["local"] = true
	}

	for _, rh := range configuredHosts {
		if rh.Host == "" || seen[rh.Host] {
			continue
		}
		seen[rh.Host] = true
		devices = append(devices, remoteDeviceEntry(rh, labels[rh.Host], statuses[rh.Host]))
	}

	var others []deviceEntry
	for _, id := range machines {
		if id == "" || seen[id] {
			continue
		}
		if canonical, isAlias := aliases[id]; isAlias && seen[canonical] {
			continue
		}
		seen[id] = true
		others = append(others, deviceEntry{
			ID:    id,
			Label: firstNonEmpty(labels[id], id),
		})
	}
	slices.SortFunc(others, func(a, b deviceEntry) int {
		if c := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	devices = append(devices, others...)

	return &jsonOutput[devicesResponse]{
		Body: devicesResponse{
			Devices:       devices,
			ReadOnly:      s.db.ReadOnly(),
			LocalEditable: isLocalDB && !s.db.ReadOnly(),
		},
	}, nil
}

func remoteDeviceEntry(host config.RemoteHost, label string, status db.RemoteSyncStatus) deviceEntry {
	var interval string
	if host.Interval > 0 {
		interval = host.Interval.String()
	}
	return deviceEntry{
		ID:    host.Host,
		Label: firstNonEmpty(label, host.Host),
		RemoteHost: &remoteHostConfigView{
			Host:        host.Host,
			Transport:   remoteTransportLabel(host),
			URL:         host.URL,
			HasToken:    host.Token != "",
			Destination: host.Destination,
			Interval:    interval,
		},
		LastSync:  status.LastSync,
		LastError: status.LastError,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (s *Server) humaUpdateDeviceLabel(
	ctx context.Context,
	in *deviceLabelUpdateInput,
) (*jsonOutput[devicesResponse], error) {
	local, err := s.requireEditableLocalDevices()
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, apiError(http.StatusBadRequest, "device id is required")
	}
	label := strings.TrimSpace(in.Body.Label)

	s.settingsApplyMu.Lock()
	defer s.settingsApplyMu.Unlock()

	s.mu.Lock()
	localID := s.localDeviceIDLocked()
	if id == localID || id == "local" {
		if label == "" {
			s.mu.Unlock()
			return nil, apiError(http.StatusBadRequest, "local machine name must be non-empty")
		}
		if err := s.cfg.SaveSettings(map[string]any{"local_machine_name": label}); err != nil {
			s.mu.Unlock()
			return nil, internalError("save local machine name", err)
		}
		s.mu.Unlock()
		if err := local.SetSyncState(ctx, db.MachineLabelKeyPrefix+localID, label); err != nil {
			return nil, internalError("save machine label", err)
		}
		return s.humaListDevices(ctx, &emptyInput{})
	}
	s.mu.Unlock()

	if err := saveNonLocalLabel(ctx, local, id, label); err != nil {
		return nil, internalError("save machine label", err)
	}
	return s.humaListDevices(ctx, &emptyInput{})
}

func (s *Server) humaCreateRemoteHost(
	ctx context.Context,
	in *remoteHostBodyInput,
) (*jsonOutput[devicesResponse], error) {
	local, err := s.requireEditableLocalDevices()
	if err != nil {
		return nil, err
	}
	rh, err := in.Body.toConfig(in.Body.Host, "")
	if err != nil {
		return nil, err
	}
	if err := s.mutateRemoteHosts(func(current []config.RemoteHost) ([]config.RemoteHost, error) {
		if slices.ContainsFunc(current, func(h config.RemoteHost) bool { return h.Host == rh.Host }) {
			return nil, apiError(http.StatusConflict, fmt.Sprintf("remote host %q already exists", rh.Host))
		}
		return append(current, rh), nil
	}); err != nil {
		return nil, err
	}
	if in.Body.Label != nil {
		if err := saveNonLocalLabel(ctx, local, rh.Host, *in.Body.Label); err != nil {
			return nil, internalError("save remote host label", err)
		}
	}
	return s.humaListDevices(ctx, &emptyInput{})
}

func (s *Server) humaUpdateRemoteHost(
	ctx context.Context,
	in *remoteHostUpdateInput,
) (*jsonOutput[devicesResponse], error) {
	local, err := s.requireEditableLocalDevices()
	if err != nil {
		return nil, err
	}
	hostKey := strings.TrimSpace(in.Host)
	if hostKey == "" {
		return nil, apiError(http.StatusBadRequest, "host is required")
	}
	if err := s.mutateRemoteHosts(func(current []config.RemoteHost) ([]config.RemoteHost, error) {
		idx := slices.IndexFunc(current, func(h config.RemoteHost) bool { return h.Host == hostKey })
		if idx < 0 {
			return nil, apiError(http.StatusNotFound, fmt.Sprintf("remote host %q not found", hostKey))
		}
		rh, err := in.Body.toConfig(hostKey, current[idx].Token)
		if err != nil {
			return nil, err
		}
		current[idx] = rh
		return current, nil
	}); err != nil {
		return nil, err
	}
	if in.Body.Label != nil {
		if err := saveNonLocalLabel(ctx, local, hostKey, *in.Body.Label); err != nil {
			return nil, internalError("save remote host label", err)
		}
	}
	return s.humaListDevices(ctx, &emptyInput{})
}

func (s *Server) humaDeleteRemoteHost(
	ctx context.Context,
	in *remoteHostPathInput,
) (*jsonOutput[devicesResponse], error) {
	if _, err := s.requireEditableLocalDevices(); err != nil {
		return nil, err
	}
	hostKey := strings.TrimSpace(in.Host)
	if hostKey == "" {
		return nil, apiError(http.StatusBadRequest, "host is required")
	}
	if err := s.mutateRemoteHosts(func(current []config.RemoteHost) ([]config.RemoteHost, error) {
		idx := slices.IndexFunc(current, func(h config.RemoteHost) bool { return h.Host == hostKey })
		if idx < 0 {
			return nil, apiError(http.StatusNotFound, fmt.Sprintf("remote host %q not found", hostKey))
		}
		return slices.Delete(current, idx, idx+1), nil
	}); err != nil {
		return nil, err
	}
	return s.humaListDevices(ctx, &emptyInput{})
}

func (s *Server) humaTestRemoteHost(
	ctx context.Context,
	in *remoteHostBodyInput,
) (*jsonOutput[remoteHostTestResponse], error) {
	if _, err := s.requireEditableLocalDevices(); err != nil {
		return nil, err
	}
	hostKey := strings.TrimSpace(in.Body.Host)
	s.mu.RLock()
	dataDir := s.cfg.DataDir
	var savedToken string
	if hostKey != "" {
		for _, h := range s.cfg.RemoteHosts {
			if h.Host == hostKey {
				savedToken = h.Token
				break
			}
		}
	}
	s.mu.RUnlock()

	effectiveHost := firstNonEmpty(hostKey, in.Body.Destination, "test-host")
	rh, err := in.Body.toConfig(effectiveHost, savedToken)
	if err != nil {
		return nil, err
	}
	if err := (config.Config{RemoteHosts: []config.RemoteHost{rh}}).ValidateRemoteHosts(); err != nil {
		return nil, apiError(http.StatusBadRequest, err.Error())
	}

	testCtx, cancel := context.WithTimeout(ctx, remoteHostTestTimeout)
	defer cancel()

	targets, err := testRemoteHostSource(testCtx, rh, remotesource.Options{
		Version: s.version.Version,
		DataDir: dataDir,
	})
	if err != nil {
		return &jsonOutput[remoteHostTestResponse]{
			Body: remoteHostTestResponse{OK: false, Error: err.Error()},
		}, nil
	}

	agents := make(map[parser.AgentType]bool)
	for agent, dirs := range targets.Dirs {
		if len(dirs) > 0 {
			agents[agent] = true
		}
	}
	for agent, files := range targets.Files {
		if len(files) > 0 {
			agents[agent] = true
		}
	}
	return &jsonOutput[remoteHostTestResponse]{
		Body: remoteHostTestResponse{OK: true, AgentCount: len(agents)},
	}, nil
}
