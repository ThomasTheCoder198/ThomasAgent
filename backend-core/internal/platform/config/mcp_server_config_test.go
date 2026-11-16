package config

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const mcpServerTestKey = "mcp-limiter-key-with-at-least-32-characters-x"

func enableMCPServer(t *testing.T) {
	t.Helper()
	setRequired(t)
	t.Setenv("CORE_MCP_SERVER_ENABLED", "true")
	t.Setenv("CORE_MCP_SERVER_LIMITER_KEY", mcpServerTestKey)
}

func TestMCPServerConfig_DefaultsNeedNoSecret(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err, "a disabled MCP server needs no secret")
	m := cfg.MCPServer
	require.False(t, m.Enabled)
	require.Equal(t, ":8086", m.ListenAddr)
	require.Equal(t, "http://localhost:8086", m.PublicOrigin)
	require.Equal(t, 30, m.CallsPerKeyPerMinute)
	require.Equal(t, 4, m.MaxConcurrentPerKey)
	require.Equal(t, 60, m.ToolCallsPerKeyPerHour)
	require.Equal(t, 20, m.AuthFailuresPerIPPerMinute)
	require.Equal(t, 10*time.Second, m.ProgressInterval)
	require.Equal(t, time.Minute, m.LastUsedResolution)
	require.Equal(t, 360*time.Hour, m.Retention)
	require.Equal(t, 24*time.Hour, m.PurgeInterval)
	require.Equal(t, 500, m.PurgeBatch)
	require.Equal(t, 80, m.KeyNameMaxRunes)
	require.Equal(t, 50, m.MaxKeysPerAgent)
}

func TestMCPServerConfig_DisabledNeedsNoSecret(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_MCP_SERVER_LIMITER_KEY", "short")
	t.Setenv("CORE_MCP_SERVER_PUBLIC_ORIGIN", "not an origin")
	_, err := Load()
	require.NoError(t, err)
}

func TestMCPServerConfig_EnabledNeedsLimiterKey(t *testing.T) {
	for _, test := range []struct{ name, key string }{{"missing", ""}, {"short", "short-limiter-key"}} {
		t.Run(test.name, func(t *testing.T) {
			enableMCPServer(t)
			t.Setenv("CORE_MCP_SERVER_LIMITER_KEY", test.key)
			_, err := Load()
			require.ErrorContains(t, err, "CORE_MCP_SERVER_LIMITER_KEY")
			require.ErrorContains(t, err, "at least 32")
			if test.key != "" {
				require.NotContains(t, err.Error(), test.key, "a key value must never reach an error")
			}
		})
	}
}

func TestMCPServerConfig_EnabledLoads(t *testing.T) {
	enableMCPServer(t)
	t.Setenv("CORE_MCP_SERVER_PUBLIC_ORIGIN", "https://mcp.example.com")
	t.Setenv("CORE_MCP_SERVER_LISTEN_ADDR", ":9996")
	cfg, err := Load()
	require.NoError(t, err)
	require.True(t, cfg.MCPServer.Enabled)
	require.Equal(t, "https://mcp.example.com", cfg.MCPServer.PublicOrigin)
	require.Equal(t, ":9996", cfg.MCPServer.ListenAddr)
	require.Equal(t, mcpServerTestKey, cfg.MCPServer.LimiterKey)
}

func TestMCPServerConfig_EnabledRejectsBadOriginAndAddr(t *testing.T) {
	for _, origin := range []string{"mcp.example.com", "ftp://mcp.example.com", "https://mcp.example.com/path", "https://"} {
		t.Run(origin, func(t *testing.T) {
			enableMCPServer(t)
			t.Setenv("CORE_MCP_SERVER_PUBLIC_ORIGIN", origin)
			_, err := Load()
			require.ErrorContains(t, err, "CORE_MCP_SERVER_PUBLIC_ORIGIN")
		})
	}
}

// An empty env value falls back to the YAML default, so the empty-address guard is checked on the struct.
func TestMCPServerConfig_EnabledRejectsEmptyListenAddr(t *testing.T) {
	cfg := MCPServerConfig{
		Enabled: true, LimiterKey: mcpServerTestKey, PublicOrigin: "http://localhost:8086", ListenAddr: ":8086",
		CallsPerKeyPerMinute: 1, MaxConcurrentPerKey: 1, ToolCallsPerKeyPerHour: 1, AuthFailuresPerIPPerMinute: 1,
		PurgeBatch: 1, KeyNameMaxRunes: 1, MaxKeysPerAgent: 1,
		ProgressInterval: time.Second, LastUsedResolution: time.Second, Retention: time.Second, PurgeInterval: time.Second,
	}
	require.Empty(t, cfg.validate())
	cfg.ListenAddr = ""
	require.ErrorContains(t, errors.Join(cfg.validate()...), "CORE_MCP_SERVER_LISTEN_ADDR")
}

func TestMCPServerConfig_RejectsNonPositiveValues(t *testing.T) {
	for _, key := range []string{
		"CALLS_PER_KEY_PER_MINUTE", "MAX_CONCURRENT_PER_KEY", "TOOL_CALLS_PER_KEY_PER_HOUR",
		"AUTH_FAILURES_PER_IP_PER_MINUTE", "PURGE_BATCH", "KEY_NAME_MAX_RUNES", "MAX_KEYS_PER_AGENT",
		"PROGRESS_INTERVAL", "LAST_USED_RESOLUTION", "RETENTION", "PURGE_INTERVAL",
	} {
		t.Run(key, func(t *testing.T) {
			setRequired(t)
			value := "0"
			switch key {
			case "PROGRESS_INTERVAL", "LAST_USED_RESOLUTION", "RETENTION", "PURGE_INTERVAL":
				value = "0s"
			}
			t.Setenv("CORE_MCP_SERVER_"+key, value)
			_, err := Load()
			require.ErrorContains(t, err, "CORE_MCP_SERVER_"+key)
		})
	}
}
