package config

import (
	"errors"
	"fmt"
	"time"
)

// MCPServerConfig bounds the per-Agent MCP server. It is off by default: the third listener, the purge job and the
// secret and origin checks apply only when Enabled, so a stack without an MCP secret keeps working.
type MCPServerConfig struct {
	Enabled bool `env:"ENABLED"`
	// ListenAddr is the third listener; it serves only the MCP endpoint (no session or /api/v1 route).
	ListenAddr string `env:"LISTEN_ADDR"`
	// PublicOrigin is the outside-facing origin of that listener; endpoint URLs shown to operators use it.
	PublicOrigin string `env:"PUBLIC_ORIGIN"`
	// LimiterKey keys the HMAC of rate-limit identities (client IPs). It is a secret.
	LimiterKey                 string        `env:"LIMITER_KEY"`
	CallsPerKeyPerMinute       int           `env:"CALLS_PER_KEY_PER_MINUTE"`
	MaxConcurrentPerKey        int           `env:"MAX_CONCURRENT_PER_KEY"`
	ToolCallsPerKeyPerHour     int           `env:"TOOL_CALLS_PER_KEY_PER_HOUR"`
	AuthFailuresPerIPPerMinute int           `env:"AUTH_FAILURES_PER_IP_PER_MINUTE"`
	ProgressInterval           time.Duration `env:"PROGRESS_INTERVAL"`
	LastUsedResolution         time.Duration `env:"LAST_USED_RESOLUTION"`
	Retention                  time.Duration `env:"RETENTION"`
	PurgeInterval              time.Duration `env:"PURGE_INTERVAL"`
	PurgeBatch                 int           `env:"PURGE_BATCH"`
	KeyNameMaxRunes            int           `env:"KEY_NAME_MAX_RUNES"`
	MaxKeysPerAgent            int           `env:"MAX_KEYS_PER_AGENT"`
}

// validate names a key in every message and never echoes a value, so a bad secret cannot reach logs.
func (c MCPServerConfig) validate() []error {
	errs := c.validatePositive()
	if !c.Enabled {
		return errs
	}
	if len(c.LimiterKey) < MinimumSecretLength {
		errs = append(errs, fmt.Errorf("CORE_MCP_SERVER_LIMITER_KEY must be at least %d characters when the MCP server is enabled", MinimumSecretLength))
	}
	if !isAbsoluteOrigin(c.PublicOrigin) {
		errs = append(errs, errors.New("CORE_MCP_SERVER_PUBLIC_ORIGIN must be an absolute http(s) origin without path or query"))
	}
	if c.ListenAddr == "" {
		errs = append(errs, errors.New("CORE_MCP_SERVER_LISTEN_ADDR must not be empty when the MCP server is enabled"))
	}
	return errs
}

func (c MCPServerConfig) validatePositive() []error {
	var errs []error
	for key, value := range map[string]int{
		"CALLS_PER_KEY_PER_MINUTE":        c.CallsPerKeyPerMinute,
		"MAX_CONCURRENT_PER_KEY":          c.MaxConcurrentPerKey,
		"TOOL_CALLS_PER_KEY_PER_HOUR":     c.ToolCallsPerKeyPerHour,
		"AUTH_FAILURES_PER_IP_PER_MINUTE": c.AuthFailuresPerIPPerMinute,
		"PURGE_BATCH":                     c.PurgeBatch,
		"KEY_NAME_MAX_RUNES":              c.KeyNameMaxRunes,
		"MAX_KEYS_PER_AGENT":              c.MaxKeysPerAgent,
	} {
		if value < 1 {
			errs = append(errs, errors.New("CORE_MCP_SERVER_"+key+" must be >= 1"))
		}
	}
	for key, value := range map[string]time.Duration{
		"PROGRESS_INTERVAL":    c.ProgressInterval,
		"LAST_USED_RESOLUTION": c.LastUsedResolution,
		"RETENTION":            c.Retention,
		"PURGE_INTERVAL":       c.PurgeInterval,
	} {
		if value <= 0 {
			errs = append(errs, errors.New("CORE_MCP_SERVER_"+key+" must be > 0"))
		}
	}
	return errs
}
