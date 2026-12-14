package planlimits

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.kenn.io/agentsview/internal/config"
)

func newSwitchService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("FAKE_SWITCH_STATE", filepath.Join(t.TempDir(), "active"))
	svc, _ := newTestService(t, config.LimitsConfig{
		Command:       script(t, "print_crossbar.sh"),
		SwitchCommand: []string{script(t, "switch_fake.sh")},
	})
	return svc
}

func signInsByAccount(t *testing.T, svc *Service) map[string]*SignIn {
	t.Helper()
	snap, err := svc.Snapshot(t.Context(), time.UTC)
	require.NoError(t, err)
	out := map[string]*SignIn{}
	for _, a := range snap.Accounts {
		out[a.AccountID] = a.SignIn
	}
	return out
}

func TestRefreshReadsSignIns(t *testing.T) {
	svc := newSwitchService(t)

	require.NoError(t, svc.Refresh(t.Context()))

	got := signInsByAccount(t, svc)
	assert.Equal(t, &SignIn{Active: true}, got["codex@1a2b3c4d"])
	assert.Equal(t, &SignIn{Switchable: true}, got["codex@5e6f7a8b"])
	assert.Nil(t, got["claude"], "an account the switch command does not report has no sign-in state")
}

func TestSwitchKeepsTheStateTheCommandPrints(t *testing.T) {
	svc := newSwitchService(t)
	require.NoError(t, svc.Refresh(t.Context()))

	require.NoError(t, svc.Switch(t.Context(), "codex@5e6f7a8b"))

	got := signInsByAccount(t, svc)
	assert.Equal(t, &SignIn{Switchable: true}, got["codex@1a2b3c4d"])
	assert.Equal(t, &SignIn{Active: true}, got["codex@5e6f7a8b"])
	// Switching to the signed-in account is a no-op.
	require.NoError(t, svc.Switch(t.Context(), "codex@5e6f7a8b"))
}

func TestSwitchReportsTheCommandsRefusal(t *testing.T) {
	svc := newSwitchService(t)
	require.NoError(t, svc.Refresh(t.Context()))

	err := svc.Switch(t.Context(), "codex@9f9f9f9f")

	var refused *SwitchRefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "Close the Codex session running in a terminal first.", refused.Message)
	assert.Equal(t, &SignIn{Active: true}, signInsByAccount(t, svc)["codex@1a2b3c4d"])
}

func TestSwitchRefusesAccountsItCannotSwitchTo(t *testing.T) {
	svc := newSwitchService(t)
	require.NoError(t, svc.Refresh(t.Context()))

	var refused *SwitchRefusedError
	assert.ErrorAs(t, svc.Switch(t.Context(), "claude"), &refused)
	assert.ErrorAs(t, svc.Switch(t.Context(), "--help"), &refused)

	off, _ := newTestService(t, config.LimitsConfig{Command: script(t, "print_crossbar.sh")})
	assert.True(t, errors.Is(off.Switch(t.Context(), "codex@1a2b3c4d"), ErrSwitchOff))
}

func TestParseSwitchOutputRejectsOtherSchemas(t *testing.T) {
	_, err := parseSwitchOutput([]byte(`{"schema":"crossbar.switch.v2","accounts":{}}`))
	require.Error(t, err)
	_, err = parseSwitchOutput([]byte(`not json`))
	require.Error(t, err)
}
