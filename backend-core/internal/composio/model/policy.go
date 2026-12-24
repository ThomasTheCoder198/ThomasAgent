package model

import (
	"context"
	stderrors "errors"
	"regexp"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// The meta tools of a Composio session keep their own names (R3).
const (
	// ToolNamePrefix starts the name of every Composio meta tool, so it tells them from App and MCP tools.
	ToolNamePrefix = "COMPOSIO_"

	ToolSearchTools      = "COMPOSIO_SEARCH_TOOLS"
	ToolGetToolSchemas   = "COMPOSIO_GET_TOOL_SCHEMAS"
	ToolManageConnection = "COMPOSIO_MANAGE_CONNECTIONS"
	ToolMultiExecute     = "COMPOSIO_MULTI_EXECUTE_TOOL"
	ToolRemoteBash       = "COMPOSIO_REMOTE_BASH_TOOL"
	ToolRemoteWorkbench  = "COMPOSIO_REMOTE_WORKBENCH"
)

// defaultPolicies is the OD-2 table: discovery and the connect link are `auto` (the user still completes OAuth at
// Composio), real app actions `ask`, and remote code execution `off`.
var defaultPolicies = map[string]appmodel.Policy{
	ToolSearchTools:      appmodel.PolicyAuto,
	ToolGetToolSchemas:   appmodel.PolicyAuto,
	ToolManageConnection: appmodel.PolicyAuto,
	ToolMultiExecute:     appmodel.PolicyAsk,
	ToolRemoteBash:       appmodel.PolicyOff,
	ToolRemoteWorkbench:  appmodel.PolicyOff,
}

// DefaultPolicy is the policy a newly discovered Composio tool starts with: the OD-2 table first, then the annotation
// rule of MCP tools (R5) for a meta tool Composio adds later.
func DefaultPolicy(name string, annotations *mcpx.ToolAnnotations) appmodel.Policy {
	if policy, ok := defaultPolicies[name]; ok {
		return policy
	}
	return mcpmodel.DefaultPolicy(annotations)
}

// toolNamePattern is the provider's tool-name rule (M3a R9). A meta tool keeps Composio's own name (R3), so a name that
// does not match is dropped, never rewritten.
var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidToolName says whether a Composio tool name may be offered to the model verbatim.
func ValidToolName(name string) bool { return toolNamePattern.MatchString(name) }

// SyncResult counts what one refresh did: tools listed, new, changed (now waiting for review), no longer listed, and
// left out because their name cannot be offered.
type SyncResult struct {
	Listed, Discovered, Changed, Missing, Dropped int
}

// FromMCP names a failure of the Composio MCP endpoint in Composio's own codes (R8, R12): a refused key is
// COMPOSIO_REJECTED, anything else that stops the endpoint answering is COMPOSIO_UNAVAILABLE. A Stop and an error that
// already carries a Composio code pass through; the result never wraps the original (its text can carry the URL).
func FromMCP(err error) error {
	switch {
	case err == nil:
		return nil
	case stderrors.Is(err, context.Canceled), stderrors.Is(err, errors.ErrComposioRejected),
		stderrors.Is(err, errors.ErrComposioUnavailable), stderrors.Is(err, errors.ErrComposioNotConfigured):
		return err
	case stderrors.Is(err, errors.ErrMCPAuthRequired):
		return errors.ErrComposioRejected
	case stderrors.Is(err, errors.ErrMCPToolFailed), stderrors.Is(err, errors.ErrValidationFailed):
		return err // the meta tool answered or the input was refused: the session itself is fine
	default:
		return errors.ErrComposioUnavailable
	}
}
