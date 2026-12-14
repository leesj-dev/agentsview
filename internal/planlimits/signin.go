package planlimits

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

// SwitchSchema is the one schema the switch command may print.
const SwitchSchema = "crossbar.switch.v1"

const (
	// SwitchCommandTimeout bounds one switch. A Claude switch quits the
	// Claude app, waits up to 20s for it to close and up to 45s for it to
	// load the new account; a Codex switch quits the Codex app for up to 30s.
	SwitchCommandTimeout = 2 * time.Minute
	// SignInReadTimeout bounds a read of the sign-in state.
	SignInReadTimeout = 20 * time.Second
	// exitSwitchFailed is the switch command's exit code for a switch it
	// refused or that failed; it still prints the state after it.
	exitSwitchFailed = 7
)

// SignIn tells whether a coding agent on the machine that runs the switch
// command is signed in to one limits account, and whether it can be
// switched to it.
type SignIn struct {
	Active     bool
	Switchable bool
}

// ErrSwitchOff reports that no switch command is configured.
var ErrSwitchOff = errors.New("account switching is not configured")

// ErrSwitchBusy reports that another switch is running.
var ErrSwitchBusy = errors.New("another account switch is running")

// SwitchRefusedError is a switch that the command or the service refused,
// with a sentence the user can read.
type SwitchRefusedError struct{ Message string }

func (e *SwitchRefusedError) Error() string { return e.Message }

// switchOutput is the switch command's JSON. Accounts are keyed by the
// same ids as the limits envelope's providers.
type switchOutput struct {
	Schema   string `json:"schema"`
	Accounts map[string]struct {
		Active     bool `json:"active"`
		Switchable bool `json:"switchable"`
	} `json:"accounts"`
}

func parseSwitchOutput(data []byte) (map[string]SignIn, error) {
	var out switchOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("cannot read the switch command output: %w", err)
	}
	if out.Schema != SwitchSchema {
		return nil, fmt.Errorf("the switch command printed schema %q, not %s", out.Schema, SwitchSchema)
	}
	signIns := make(map[string]SignIn, len(out.Accounts))
	for id, a := range out.Accounts {
		signIns[id] = SignIn{Active: a.Active, Switchable: a.Switchable}
	}
	return signIns, nil
}

// SwitchEnabled reports whether a switch command is configured.
func (s *Service) SwitchEnabled() bool {
	return s.Enabled() && len(s.cfg.SwitchCommand) > 0
}

// readSignIns runs the switch command with no account and keeps what it
// reports. A read that fails keeps the last state and is logged; a switch
// that is running updates the state itself, so a read then does nothing.
func (s *Service) readSignIns(ctx context.Context) {
	if !s.SwitchEnabled() || !s.switchMu.TryLock() {
		return
	}
	defer s.switchMu.Unlock()
	res := runCommand(ctx, s.cfg.SwitchCommand, SignInReadTimeout, MaxOutputBytes)
	if failure := switchFailure(res); failure != "" {
		log.Printf("limits: reading sign-ins: %s", failure)
		return
	}
	signIns, err := parseSwitchOutput(res.stdout)
	if err != nil {
		log.Printf("limits: reading sign-ins: %v", err)
		return
	}
	s.mu.Lock()
	s.signIns = signIns
	s.mu.Unlock()
}

// Switch signs the coding agent that accountID belongs to in to that
// account, through the switch command, and keeps the state it prints. The
// command runs under the daemon's lifetime rather than ctx: a client that
// goes away mid-switch must not leave a desktop app quit.
func (s *Service) Switch(ctx context.Context, accountID string) error {
	if !s.SwitchEnabled() {
		return ErrSwitchOff
	}
	s.mu.Lock()
	signIn, known := s.signIns[accountID]
	s.mu.Unlock()
	switch {
	case !known:
		return &SwitchRefusedError{Message: "this account has no sign-in to switch to on the limits machine"}
	case signIn.Active:
		return nil
	case !signIn.Switchable:
		return &SwitchRefusedError{Message: "this account was never signed in on the limits machine, so there is nothing to switch to"}
	}
	if !s.switchMu.TryLock() {
		return ErrSwitchBusy
	}
	done := make(chan error, 1)
	go func() {
		defer s.switchMu.Unlock()
		done <- s.runSwitch(accountID)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) runSwitch(accountID string) error {
	argv := append(append([]string(nil), s.cfg.SwitchCommand...), accountID)
	res := runCommand(s.lifetime, argv, SwitchCommandTimeout, MaxOutputBytes)
	// The command prints the state after a failed switch too.
	if res.startErr == nil && !res.timedOut && !res.overflow &&
		(res.exitCode == 0 || res.exitCode == exitSwitchFailed) {
		if signIns, err := parseSwitchOutput(res.stdout); err == nil {
			s.mu.Lock()
			s.signIns = signIns
			s.mu.Unlock()
		}
	}
	switch {
	case res.exitCode == exitSwitchFailed || res.exitCode == exitConfigError:
		// The CLI prefixes its messages with its own name.
		msg := strings.TrimPrefix(excerpt(res.stderr), "crossbar: ")
		if msg == "" {
			msg = "the switch command refused the switch"
		}
		return &SwitchRefusedError{Message: msg}
	case switchFailure(res) != "":
		return errors.New(switchFailure(res))
	}
	return nil
}

func switchFailure(res result) string {
	switch {
	case res.startErr != nil:
		return withDetail("cannot run the switch command", res.startErr.Error())
	case res.timedOut:
		return "the switch command timed out"
	case res.overflow:
		return "the switch command printed too much output"
	case res.exitCode != 0:
		return withDetail(fmt.Sprintf("the switch command exited with status %d", res.exitCode), res.stderr)
	}
	return ""
}
