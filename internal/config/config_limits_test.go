package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLimitsConfigTOMLLoadAndDefaults(t *testing.T) {
	tests := []struct {
		name string
		data map[string]any
		want LimitsConfig
	}{
		{name: "absent_section_is_off", data: map[string]any{}, want: LimitsConfig{Interval: 5 * time.Minute, Timeout: 15 * time.Second}},
		{name: "command_only_keeps_defaults", data: map[string]any{"limits": map[string]any{"command": " /opt/limits-cli "}}, want: LimitsConfig{Command: "/opt/limits-cli", Interval: 5 * time.Minute, Timeout: 15 * time.Second}},
		{name: "full_section", data: map[string]any{"limits": map[string]any{
			"command": "/opt/limits-cli", "refresh_command": []string{"/opt/limits-cli", "refresh"},
			"switch_command": []string{"/opt/limits-cli", "switch"},
			"interval":       "2m", "timeout": "30s",
		}}, want: LimitsConfig{
			Command: "/opt/limits-cli", RefreshCommand: []string{"/opt/limits-cli", "refresh"},
			SwitchCommand: []string{"/opt/limits-cli", "switch"},
			Interval:      2 * time.Minute, Timeout: 30 * time.Second,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadMinimalWithConfig(t, tt.data)
			assert.Equal(t, tt.want, cfg.Limits)
			assert.Equal(t, tt.want.Command != "", cfg.Limits.Enabled())
		})
	}
}

func TestLimitsConfigValidate(t *testing.T) {
	base := LimitsConfig{Command: "/opt/limits-cli", Interval: time.Minute, Timeout: time.Second}
	with := func(mut func(*LimitsConfig)) LimitsConfig {
		c := base
		mut(&c)
		return c
	}
	tests := []struct {
		name    string
		config  LimitsConfig
		wantErr string
	}{
		{name: "off_ignores_everything", config: LimitsConfig{Interval: -1}},
		{name: "valid", config: base},
		{name: "zero_interval", config: with(func(c *LimitsConfig) { c.Interval = 0 }), wantErr: "[limits] interval must be positive"},
		{name: "zero_timeout", config: with(func(c *LimitsConfig) { c.Timeout = 0 }), wantErr: "[limits] timeout must be positive"},
		{name: "blank_refresh_program", config: with(func(c *LimitsConfig) { c.RefreshCommand = []string{" "} }), wantErr: "[limits] refresh_command must start with a program"},
		{name: "blank_switch_program", config: with(func(c *LimitsConfig) { c.SwitchCommand = []string{""} }), wantErr: "[limits] switch_command must start with a program"},
		{name: "nul_in_switch_arg", config: with(func(c *LimitsConfig) { c.SwitchCommand = []string{"/opt/limits-cli", "a\x00b"} }), wantErr: "[limits] switch_command[1] contains a NUL byte"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
