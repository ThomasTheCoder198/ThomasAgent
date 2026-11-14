package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
)

const paramAgentID = "agentId"

// ServeMCP adapts the MCP handler to a gin route that carries the :agentId parameter. The verifier and the protocol
// layer read plain net/http requests, so the parameter is copied into the request's path value first; without it
// every key would be refused as another Agent's.
func ServeMCP(handler http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.SetPathValue(service.PathParamAgentID, c.Param(paramAgentID))
		handler.ServeHTTP(c.Writer, c.Request)
	}
}
