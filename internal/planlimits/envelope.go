// Package planlimits reads plan limits for provider accounts from a CLI such
// as OpenUsage or CrossBar, stores the latest reading and a short sample
// history in the archive, and serves them to the glance page.
package planlimits

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/db"
)

// Schemas the reader accepts. Both print one envelope shape.
const (
	SchemaOpenUsage = "openusage.limits.v2"
	SchemaCrossBar  = "crossbar.limits.v2"
)

// ErrUnknownSchema reports an envelope whose schema is not accepted. The
// reader stores nothing for it, so a format change is visible instead of
// silently misread.
var ErrUnknownSchema = errors.New("unsupported limits schema")

type envelope struct {
	Schema      string                   `json:"schema"`
	GeneratedAt string                   `json:"generatedAt"`
	Providers   map[string]providerEntry `json:"providers"`
}

type providerEntry struct {
	DisplayName string         `json:"displayName"`
	Plan        string         `json:"plan"`
	FetchedAt   string         `json:"fetchedAt"`
	ExpiresAt   string         `json:"expiresAt"`
	Resources   jsontext.Value `json:"resources"`
}

// resourceFields are the members of a consumption resource that samples keep.
type resourceFields struct {
	Kind          string   `json:"kind"`
	Used          *float64 `json:"used"`
	Limit         *float64 `json:"limit"`
	ResetsAt      string   `json:"resetsAt"`
	WindowSeconds *float64 `json:"windowSeconds"`
}

// parsed is a validated envelope ready to store.
type parsed struct {
	schema  string
	reading db.PlanLimitReading
}

func supportedSchema(schema string) bool {
	return schema == SchemaOpenUsage || schema == SchemaCrossBar
}

// peekSchema returns the envelope's schema member, or "" when it has none.
func peekSchema(data []byte) (string, error) {
	var head struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return "", err
	}
	return head.Schema, nil
}

// parseEnvelope decodes one envelope. It returns ErrUnknownSchema, wrapped
// with the schema seen, for any schema other than the two accepted ones.
// Fields the source leaves out stay absent: nothing is filled with zeros.
func parseEnvelope(data []byte, observed time.Time) (parsed, error) {
	schema, err := peekSchema(data)
	if err != nil {
		return parsed{}, fmt.Errorf("decoding limits output: %w", err)
	}
	if !supportedSchema(schema) {
		return parsed{schema: schema}, fmt.Errorf("%w %q", ErrUnknownSchema, schema)
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return parsed{}, fmt.Errorf("decoding limits output: %w", err)
	}
	generated := parseTime(env.GeneratedAt)

	keys := make([]string, 0, len(env.Providers))
	for key := range env.Providers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	out := parsed{schema: schema, reading: db.PlanLimitReading{ObservedAt: observed}}
	for _, key := range keys {
		entry := env.Providers[key]
		if strings.TrimSpace(key) == "" {
			continue
		}
		fetched := parseTime(entry.FetchedAt)
		if fetched.IsZero() {
			// Without a fetch time the reading cannot be ordered against
			// older ones; the envelope's own time is the best evidence.
			fetched = generated
		}
		if fetched.IsZero() {
			fetched = observed
		}
		resources := entry.Resources
		if len(resources) == 0 || resources.Kind() != '{' {
			resources = jsontext.Value("{}")
		} else if err := resources.Compact(); err != nil {
			return parsed{}, fmt.Errorf("compacting resources of %s: %w", key, err)
		}
		out.reading.Accounts = append(out.reading.Accounts, db.PlanLimitAccount{
			AccountID:    key,
			ProviderKind: providerKind(key),
			DisplayName:  entry.DisplayName,
			Plan:         entry.Plan,
			FetchedAt:    fetched,
			ExpiresAt:    parseTime(entry.ExpiresAt),
			Resources:    resources,
			SourceSchema: schema,
			ObservedAt:   observed,
		})
		samples, err := samplesOf(key, fetched, resources)
		if err != nil {
			return parsed{}, err
		}
		out.reading.Samples = append(out.reading.Samples, samples...)
	}
	return out, nil
}

// samplesOf returns one sample for each consumption resource that reports a
// used amount.
func samplesOf(
	account string, fetched time.Time, resources jsontext.Value,
) ([]db.PlanLimitSample, error) {
	var byKey map[string]jsontext.Value
	if err := json.Unmarshal(resources, &byKey); err != nil {
		return nil, fmt.Errorf("decoding resources of %s: %w", account, err)
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []db.PlanLimitSample
	for _, key := range keys {
		var f resourceFields
		if err := json.Unmarshal(byKey[key], &f); err != nil {
			// A resource of an unexpected shape stays in resources_json
			// but yields no sample.
			continue
		}
		if f.Kind != "consumption" || f.Used == nil {
			continue
		}
		sample := db.PlanLimitSample{
			AccountID: account, ResourceKey: key, FetchedAt: fetched,
			Used: f.Used, Limit: f.Limit, ResetsAt: parseTime(f.ResetsAt),
		}
		if f.WindowSeconds != nil && *f.WindowSeconds > 0 {
			sample.WindowSeconds = int64(*f.WindowSeconds)
		}
		out = append(out, sample)
	}
	return out, nil
}

// providerKind is the part of an account id before "@"; an id without one is
// its own kind.
func providerKind(accountID string) string {
	if kind, _, ok := strings.Cut(accountID, "@"); ok && kind != "" {
		return kind
	}
	return accountID
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
