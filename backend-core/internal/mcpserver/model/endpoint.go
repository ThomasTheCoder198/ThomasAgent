package model

import (
	"strings"

	"github.com/google/uuid"
)

// EndpointRoute is the route of one Agent MCP endpoint, shared by the listener that serves it and the
// operator API that shows it. The listener mounts the gin form below.
const (
	EndpointRoute  = "/mcp/v1/agents/:agentId"
	endpointPrefix = "/mcp/v1/agents/"
)

// EndpointURL is the address an outside app connects to for the Agent; origin is CORE_MCP_SERVER_PUBLIC_ORIGIN.
func EndpointURL(origin string, agentID uuid.UUID) string {
	return strings.TrimRight(origin, "/") + endpointPrefix + agentID.String()
}
