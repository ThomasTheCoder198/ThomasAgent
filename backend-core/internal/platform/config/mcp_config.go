package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

// defaultHTTPPort completes a http URL's host:port when the URL names no port, for the allowlist comparison.
const defaultHTTPPort = "80"

// MCPConfig bounds the MCP client platform (M3b R7, R11): dialing a server, calling a tool, the response cap, the
// sync cadence and the OAuth flow. The allowlist names the only hosts that may use http or a private address.
type MCPConfig struct {
	ConnectTimeout   time.Duration `env:"CONNECT_TIMEOUT"`
	ToolTimeout      time.Duration `env:"TOOL_TIMEOUT"`
	MaxResponseBytes int64         `env:"MAX_RESPONSE_BYTES"`
	PrivateAllowlist []string      `env:"PRIVATE_ALLOWLIST" envSeparator:","`
	RefreshInterval  time.Duration `env:"REFRESH_INTERVAL"`
	ListMaxPages     int           `env:"LIST_MAX_PAGES"`
	OAuthStateTTL    time.Duration `env:"OAUTH_STATE_TTL"`
	// OAuthRedirectURL is the public URL of core's OAuth callback; empty until an operator configures OAuth servers.
	OAuthRedirectURL string        `env:"OAUTH_REDIRECT_URL"`
	OAuthRefreshSkew time.Duration `env:"OAUTH_REFRESH_SKEW"`
}

func (c MCPConfig) validate(runDeadline time.Duration) []error {
	var errs []error
	if c.ConnectTimeout <= 0 {
		errs = append(errs, errors.New("CORE_MCP_CONNECT_TIMEOUT must be > 0"))
	}
	if c.ToolTimeout <= 0 || (runDeadline > 0 && c.ToolTimeout > runDeadline) {
		errs = append(errs, errors.New("CORE_MCP_TOOL_TIMEOUT must be > 0 and <= CORE_CHAT_RUN_DEADLINE"))
	}
	return append(errs, c.validateLimits()...)
}

// validateLimits checks the sizes, cadences and destinations of MCP servers.
func (c MCPConfig) validateLimits() []error {
	var errs []error
	if c.MaxResponseBytes < 1 {
		errs = append(errs, errors.New("CORE_MCP_MAX_RESPONSE_BYTES must be >= 1"))
	}
	if c.RefreshInterval <= 0 {
		errs = append(errs, errors.New("CORE_MCP_REFRESH_INTERVAL must be > 0"))
	}
	if c.ListMaxPages < 1 {
		errs = append(errs, errors.New("CORE_MCP_LIST_MAX_PAGES must be >= 1"))
	}
	if c.OAuthStateTTL <= 0 {
		errs = append(errs, errors.New("CORE_MCP_OAUTH_STATE_TTL must be > 0"))
	}
	if c.OAuthRefreshSkew <= 0 {
		errs = append(errs, errors.New("CORE_MCP_OAUTH_REFRESH_SKEW must be > 0"))
	}
	if err := outbound.ValidatePrivateAllowlist(c.PrivateAllowlist); err != nil {
		errs = append(errs, fmt.Errorf("CORE_MCP_PRIVATE_ALLOWLIST: %w", err))
	}
	if c.OAuthRedirectURL != "" {
		if err := validateOutboundURL(c.OAuthRedirectURL, c.PrivateAllowlist, true); err != nil {
			errs = append(errs, fmt.Errorf("CORE_MCP_OAUTH_REDIRECT_URL %w", err))
		}
	}
	return errs
}

// ComposioConfig bounds the Composio integration (M3b R11–R13). Composio URLs share the MCP private allowlist so the
// fake Composio of the dev stack can use http.
type ComposioConfig struct {
	APIKey         string        `env:"API_KEY" json:"-" yaml:"-"`
	BaseURL        string        `env:"BASE_URL"`
	MCPOrigins     []string      `env:"MCP_ORIGINS" envSeparator:","`
	ConnectHosts   []string      `env:"CONNECT_HOSTS" envSeparator:","`
	ConnectLinkTTL time.Duration `env:"CONNECT_LINK_TTL"`
	Timeout        time.Duration `env:"TIMEOUT"`
	MaxToolkits    int           `env:"MAX_TOOLKITS"`
	// CatalogTTL and CatalogCacheEntries bound the in-process cache of Composio's toolkit catalog.
	CatalogTTL          time.Duration `env:"CATALOG_TTL"`
	CatalogCacheEntries int           `env:"CATALOG_CACHE_ENTRIES"`
	// CallbackURL is the absolute web page Composio returns the user to after authorizing.
	CallbackURL string `env:"CALLBACK_URL"`
}

func (c ComposioConfig) validate(allowlist []string) []error {
	var errs []error
	if err := validateOutboundURL(c.BaseURL, allowlist, false); err != nil {
		errs = append(errs, fmt.Errorf("CORE_COMPOSIO_BASE_URL %w", err))
	}
	for _, origin := range c.MCPOrigins {
		if err := validateOutboundURL(origin, allowlist, false); err != nil {
			errs = append(errs, fmt.Errorf("CORE_COMPOSIO_MCP_ORIGINS entry %q %w", origin, err))
		}
	}
	for _, host := range c.ConnectHosts {
		if host == "" || strings.ContainsAny(host, "/:@?#") {
			errs = append(errs, errors.New("CORE_COMPOSIO_CONNECT_HOSTS entries must be bare host names"))
			break
		}
	}
	if c.ConnectLinkTTL <= 0 {
		errs = append(errs, errors.New("CORE_COMPOSIO_CONNECT_LINK_TTL must be > 0"))
	}
	if c.Timeout <= 0 {
		errs = append(errs, errors.New("CORE_COMPOSIO_TIMEOUT must be > 0"))
	}
	if c.MaxToolkits < 1 {
		errs = append(errs, errors.New("CORE_COMPOSIO_MAX_TOOLKITS must be >= 1"))
	}
	errs = append(errs, c.validateCatalog()...)
	return errs
}

// validateCatalog checks the catalog cache bounds and the callback page.
func (c ComposioConfig) validateCatalog() []error {
	var errs []error
	if c.CatalogTTL <= 0 {
		errs = append(errs, errors.New("CORE_COMPOSIO_CATALOG_TTL must be > 0"))
	}
	if c.CatalogCacheEntries < 1 {
		errs = append(errs, errors.New("CORE_COMPOSIO_CATALOG_CACHE_ENTRIES must be >= 1"))
	}
	if !validCallbackURL(c.CallbackURL) {
		errs = append(errs, errors.New("CORE_COMPOSIO_CALLBACK_URL must be an absolute http(s) URL without query or fragment"))
	}
	return errs
}

// validCallbackURL accepts an absolute http(s) page URL with no credentials, query or fragment: the callback is a fixed
// page, so nothing a request could add (an open redirect, a token) belongs in it.
func validCallbackURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return parsed.Scheme == "https" || parsed.Scheme == "http"
}

// AuditRetentionConfig bounds the purge of tool.call audit rows (M3b OD-5); other audit actions are kept.
type AuditRetentionConfig struct {
	ToolCallRetention time.Duration `env:"TOOL_CALL_RETENTION"`
	RetentionInterval time.Duration `env:"RETENTION_INTERVAL"`
	RetentionTimeout  time.Duration `env:"RETENTION_TIMEOUT"`
	RetentionBatch    int           `env:"RETENTION_BATCH"`
}

func (c AuditRetentionConfig) validate() []error {
	var errs []error
	if c.ToolCallRetention <= 0 {
		errs = append(errs, errors.New("CORE_AUDIT_TOOL_CALL_RETENTION must be > 0"))
	}
	if c.RetentionInterval <= 0 {
		errs = append(errs, errors.New("CORE_AUDIT_RETENTION_INTERVAL must be > 0"))
	}
	if c.RetentionTimeout <= 0 {
		errs = append(errs, errors.New("CORE_AUDIT_RETENTION_TIMEOUT must be > 0"))
	}
	if c.RetentionBatch < 1 {
		errs = append(errs, errors.New("CORE_AUDIT_RETENTION_BATCH must be >= 1"))
	}
	return errs
}

// validateOutboundURL wants an absolute https URL with a host; plain http is accepted only when its exact host:port is
// on the private allowlist. withPath keeps a path (callbacks); origins and bases must be a bare origin.
func validateOutboundURL(raw string, allowlist []string, withPath bool) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("must be an absolute URL without credentials, query or fragment")
	}
	if !withPath && parsed.Path != "" && parsed.Path != rootPath {
		return errors.New("must be an origin without a path")
	}
	return validateScheme(parsed, allowlist)
}

func validateScheme(parsed *url.URL, allowlist []string) error {
	switch parsed.Scheme {
	case schemeHTTPS:
		return nil
	case schemeHTTP:
		if slices.Contains(allowlist, hostPort(parsed)) {
			return nil
		}
		return errors.New("must use https unless its host:port is in CORE_MCP_PRIVATE_ALLOWLIST")
	default:
		return errors.New("must use https")
	}
}

func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = defaultHTTPPort
	}
	return net.JoinHostPort(u.Hostname(), port)
}
