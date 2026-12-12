package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	// DefaultLimitsInterval is how often the limits command runs.
	DefaultLimitsInterval = 5 * time.Minute
	// DefaultLimitsTimeout bounds one run of the limits command.
	DefaultLimitsTimeout = 15 * time.Second
)

// LimitsConfig configures the optional plan-limits reader. AgentsView runs
// Command, which prints a limits envelope (OpenUsage or CrossBar), and stores
// what it reports. The section is off while Command is empty.
type LimitsConfig struct {
	// Command is the absolute path of a CLI that takes no arguments.
	Command string `json:"-" toml:"command"`
	// RefreshCommand is an optional argv run before a manual refresh asks
	// the source to fetch again. It is never run on the schedule.
	RefreshCommand []string `json:"-" toml:"refresh_command"`
	// Interval is the time between scheduled runs of Command.
	Interval time.Duration `json:"-" toml:"interval"`
	// Timeout bounds one run of Command.
	Timeout time.Duration `json:"-" toml:"timeout"`
}

// Enabled reports whether a limits command is configured.
func (c LimitsConfig) Enabled() bool { return strings.TrimSpace(c.Command) != "" }

func defaultLimitsConfig() LimitsConfig {
	return LimitsConfig{Interval: DefaultLimitsInterval, Timeout: DefaultLimitsTimeout}
}

// Validate checks the enabled section's settings.
func (c LimitsConfig) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if c.Interval <= 0 {
		return errors.New("[limits] interval must be positive")
	}
	if c.Timeout <= 0 {
		return errors.New("[limits] timeout must be positive")
	}
	if len(c.RefreshCommand) > 0 && strings.TrimSpace(c.RefreshCommand[0]) == "" {
		return errors.New("[limits] refresh_command must start with a program")
	}
	for i, arg := range c.RefreshCommand {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("[limits] refresh_command[%d] contains a NUL byte", i)
		}
	}
	return nil
}

func mergeLimitsTOML(dst *LimitsConfig, src LimitsConfig, meta toml.MetaData) {
	if meta.IsDefined("limits", "command") {
		dst.Command = strings.TrimSpace(src.Command)
	}
	if meta.IsDefined("limits", "refresh_command") {
		dst.RefreshCommand = append([]string(nil), src.RefreshCommand...)
	}
	if meta.IsDefined("limits", "interval") {
		dst.Interval = src.Interval
	}
	if meta.IsDefined("limits", "timeout") {
		dst.Timeout = src.Timeout
	}
}
