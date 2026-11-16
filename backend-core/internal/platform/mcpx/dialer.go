package mcpx

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

type Transport string

const (
	TransportStreamableHTTP Transport = "streamable_http"
	TransportSSE            Transport = "sse"
	clientName                        = "thomas-core"
	developmentVersion                = "dev"
	protocolVersion                   = "2025-11-25"
)

type Endpoint struct {
	URL       string
	Transport Transport
	Headers   func(context.Context) (http.Header, error)
}
type Tool struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	InputSchema json.RawMessage  `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations"`
}
type ToolAnnotations struct {
	ReadOnlyHint    *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool `json:"openWorldHint,omitempty"`
}
type CallResult struct {
	ModelText   string
	UIOutput    json.RawMessage
	IsError     bool
	ToolMessage string
}
type Session interface {
	ListTools(context.Context) ([]Tool, error)
	CallTool(ctx context.Context, name string, input json.RawMessage, opts ...CallOption) (CallResult, error)
	Close() error
}

// CallOption tunes one CallTool. WithMaxOutputChars is required: the run passes ChatConfig.ToolOutputMaxChars so MCP
// output is capped exactly like every other tool's, and mcpx keeps no copy of that number.
type CallOption func(*callOptions)

type callOptions struct {
	maxOutputChars int
	capSet         bool
}

func WithMaxOutputChars(n int) CallOption {
	return func(o *callOptions) { o.maxOutputChars, o.capSet = n, true }
}

type Dialer interface {
	Connect(context.Context, Endpoint) (Session, error)
}
type dialer struct {
	httpClient *http.Client
	cfg        config.MCPConfig
}

// NewDialer accepts a guarded, instrumented client from the composition root. A nil client builds the guard directly.
// Logging belongs to the caller; SDK logging is discarded to keep third-party content out of boundary logs.
func NewDialer(httpClient *http.Client, cfg config.MCPConfig, _ *slog.Logger) Dialer {
	return &dialer{httpClient: httpClient, cfg: cfg}
}

func GuardConfig(cfg config.MCPConfig) outbound.GuardConfig {
	return outbound.GuardConfig{Timeout: cfg.ToolTimeout, PrivateAllowlist: cfg.PrivateAllowlist, Rejected: errors.ErrMCPDestinationRejected, Unavailable: errors.ErrMCPUnavailable, TimedOut: errors.ErrMCPUnavailable}
}

func (d *dialer) Connect(ctx context.Context, ep Endpoint) (Session, error) {
	client, err := d.client(ep)
	if err != nil {
		return nil, err
	}
	transport, err := d.transport(ep, client)
	if err != nil {
		return nil, err
	}
	return d.connect(ctx, transport)
}

func (d *dialer) client(ep Endpoint) (*http.Client, error) {
	origin, err := url.Parse(ep.URL)
	if err != nil || origin.Host == "" || origin.User != nil || origin.Fragment != "" || !outbound.IsSupportedScheme(origin.Scheme) {
		return nil, errors.ErrMCPDestinationRejected
	}
	base := d.httpClient
	if base == nil {
		base, err = outbound.NewGuardedClient(GuardConfig(d.cfg))
		if err != nil {
			return nil, err
		}
	}
	return endpointClient(base, origin, ep.Headers, d.cfg.MaxResponseBytes), nil
}

func (d *dialer) connect(ctx context.Context, transport mcp.Transport) (Session, error) {
	clientSDK := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: coreVersion()}, &mcp.ClientOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true}})
	// SSE owns its initial GET for the session's lifetime. Cancel only failed handshakes or a closed session.
	ctx, state := operationContext(ctx)
	connectCtx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(d.cfg.ConnectTimeout, cancel)
	connected, err := clientSDK.Connect(connectCtx, transport, &mcp.ClientSessionOptions{ProtocolVersion: protocolVersion})
	timer.Stop()
	if err != nil {
		cancel()
		if failure := state.failure(); failure != nil {
			return nil, failure
		}
		return nil, mapError(err, false)
	}
	return &session{sdk: connected, cfg: d.cfg, cancel: cancel, streamFailure: state}, nil
}

func (d *dialer) transport(ep Endpoint, client *http.Client) (mcp.Transport, error) {
	switch ep.Transport {
	case TransportStreamableHTTP:
		return &mcp.StreamableClientTransport{Endpoint: ep.URL, HTTPClient: client, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: int(d.cfg.MaxResponseBytes)}, nil
	case TransportSSE:
		return &mcp.SSEClientTransport{Endpoint: ep.URL, HTTPClient: client, MaxEventSize: int(d.cfg.MaxResponseBytes)}, nil
	default:
		return nil, errors.ErrValidationFailed
	}
}

func coreVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return developmentVersion
}

// CoreVersion is the version core reports as an MCP implementation, client or server.
func CoreVersion() string { return coreVersion() }
