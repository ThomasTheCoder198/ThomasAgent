package model

import (
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// The meta tools of a Composio session keep their own names (R3).
const (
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
