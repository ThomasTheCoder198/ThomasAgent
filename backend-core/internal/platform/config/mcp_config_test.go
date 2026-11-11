package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoad_MCPDefaults(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 5*time.Second, cfg.MCP.ConnectTimeout)
	require.Equal(t, 30*time.Second, cfg.MCP.ToolTimeout)
	require.EqualValues(t, 1048576, cfg.MCP.MaxResponseBytes)
	require.Empty(t, cfg.MCP.PrivateAllowlist)
	require.Equal(t, time.Hour, cfg.MCP.RefreshInterval)
	require.Equal(t, 20, cfg.MCP.ListMaxPages)
	require.Equal(t, 10*time.Minute, cfg.MCP.OAuthStateTTL)
	require.Empty(t, cfg.MCP.OAuthRedirectURL)
	require.Equal(t, 60*time.Second, cfg.MCP.OAuthRefreshSkew)
	require.LessOrEqual(t, cfg.MCP.ToolTimeout, cfg.Chat.RunDeadline)
}

func TestLoad_ComposioAndAuditDefaults(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "https://backend.composio.dev", cfg.Composio.BaseURL)
	require.Equal(t, []string{"https://backend.composio.dev", "https://app.composio.dev"}, cfg.Composio.MCPOrigins)
	require.Equal(t, []string{"connect.composio.dev"}, cfg.Composio.ConnectHosts)
	require.Equal(t, 10*time.Minute, cfg.Composio.ConnectLinkTTL)
	require.Equal(t, 15*time.Second, cfg.Composio.Timeout)
	require.Equal(t, 50, cfg.Composio.MaxToolkits)
	require.Equal(t, 10*time.Minute, cfg.Composio.CatalogTTL)
	require.Equal(t, 200, cfg.Composio.CatalogCacheEntries)
	require.Equal(t, "http://localhost:3000/tools/composio/connected", cfg.Composio.CallbackURL)
	require.Equal(t, 2160*time.Hour, cfg.Audit.ToolCallRetention)
	require.Equal(t, 24*time.Hour, cfg.Audit.RetentionInterval)
	require.Equal(t, 10*time.Minute, cfg.Audit.RetentionTimeout)
	require.Equal(t, 1000, cfg.Audit.RetentionBatch)
}

func TestLoad_MCPOverrides(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_MCP_TOOL_TIMEOUT", "10s")
	t.Setenv("CORE_MCP_PRIVATE_ALLOWLIST", "sample-mcp:8200,fake-composio:8300")
	t.Setenv("CORE_MCP_OAUTH_REDIRECT_URL", "https://core.example.com/api/v1/mcp/oauth/callback")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 10*time.Second, cfg.MCP.ToolTimeout)
	require.Equal(t, []string{"sample-mcp:8200", "fake-composio:8300"}, cfg.MCP.PrivateAllowlist)
}

func TestLoad_AllowlistedHostsMayUseHTTP(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_MCP_PRIVATE_ALLOWLIST", "fake-composio:8300")
	t.Setenv("CORE_COMPOSIO_BASE_URL", "http://fake-composio:8300")
	t.Setenv("CORE_COMPOSIO_MCP_ORIGINS", "http://fake-composio:8300")
	_, err := Load()
	require.NoError(t, err)
}

func TestLoad_RejectsInvalidMCPSettings(t *testing.T) {
	cases := map[string]string{
		"CORE_MCP_CONNECT_TIMEOUT":       "0s",
		"CORE_MCP_TOOL_TIMEOUT":          "0",
		"CORE_MCP_MAX_RESPONSE_BYTES":    "0",
		"CORE_MCP_REFRESH_INTERVAL":      "0s",
		"CORE_MCP_LIST_MAX_PAGES":        "0",
		"CORE_MCP_OAUTH_STATE_TTL":       "0s",
		"CORE_MCP_OAUTH_REFRESH_SKEW":    "0s",
		"CORE_MCP_PRIVATE_ALLOWLIST":     "sample-mcp",
		"CORE_MCP_OAUTH_REDIRECT_URL":    "http://core.example.com/cb",
		"CORE_COMPOSIO_BASE_URL":         "http://backend.composio.dev",
		"CORE_COMPOSIO_MCP_ORIGINS":      "http://app.composio.dev",
		"CORE_COMPOSIO_CONNECT_HOSTS":    "https://connect.composio.dev",
		"CORE_COMPOSIO_CONNECT_LINK_TTL": "0s",
		"CORE_COMPOSIO_TIMEOUT":          "0s",
		"CORE_COMPOSIO_MAX_TOOLKITS":     "0",
		"CORE_AUDIT_TOOL_CALL_RETENTION": "0s",
		"CORE_AUDIT_RETENTION_INTERVAL":  "0s",
		"CORE_AUDIT_RETENTION_TIMEOUT":   "0s",
		"CORE_AUDIT_RETENTION_BATCH":     "0",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			setRequired(t)
			t.Setenv(name, value)
			_, err := Load()
			require.ErrorContains(t, err, name)
		})
	}
}

func TestLoad_AuditRetentionTimeoutOverride(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_AUDIT_RETENTION_TIMEOUT", "30s")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 30*time.Second, cfg.Audit.RetentionTimeout)
}

func TestLoad_RejectsMCPToolTimeoutAboveRunDeadline(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_MCP_TOOL_TIMEOUT", "100h")
	_, err := Load()
	require.ErrorContains(t, err, "CORE_MCP_TOOL_TIMEOUT")
}

func TestLoad_ComposioPlatformSecretFromEnvironment(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_COMPOSIO_API_KEY", "synthetic-platform-key")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "synthetic-platform-key", cfg.Composio.APIKey)
}

func TestComposioConfig_CallbackURLMustBeAnAbsolutePageWithoutQuery(t *testing.T) {
	valid := ComposioConfig{BaseURL: "https://backend.composio.dev", ConnectLinkTTL: time.Minute, Timeout: time.Second, MaxToolkits: 1,
		CatalogTTL: time.Minute, CatalogCacheEntries: 1, CallbackURL: "https://app.example.test/tools/composio/connected"}
	require.Empty(t, valid.validate(nil))
	for _, bad := range []string{"", "/relative", "ftp://x.test/a", "https://app.example.test/a?next=evil", "https://u:p@app.example.test/a"} {
		cfg := valid
		cfg.CallbackURL = bad
		require.NotEmpty(t, cfg.validate(nil), bad)
	}
}
