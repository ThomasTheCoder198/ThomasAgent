package main

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// publicPaths take no session or CSRF, so they have no 401 or 403 to document: the probes, the JWKS and the MCP OAuth
// callback (found by its signed state, M3b), and the member sign-in routes (RBAC B7), which exist to get a session.
var publicPaths = map[string]bool{
	"/healthz":                     true,
	"/readyz":                      true,
	"/.well-known/jwks.json":       true,
	"/api/v1/mcp/oauth/callback":   true,
	"/api/v1/auth/providers":       true,
	"/api/v1/auth/google/start":    true,
	"/api/v1/auth/google/callback": true,
}

// publicPrefixes are the widget listener's surfaces (M7): the visitor token, not a session, authenticates them, and
// they never take a CSRF header.
var publicPrefixes = []string{"/public/", "/widget/"}

func isPublicPath(path string) bool {
	if publicPaths[path] {
		return true
	}
	for _, prefix := range publicPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func TestOpenAPIDocumentsAuthenticationAndMutationErrors(t *testing.T) {
	raw, err := os.ReadFile(openAPIPath)
	require.NoError(t, err)
	type operation struct {
		Responses map[string]struct {
			Ref string `yaml:"$ref"`
		} `yaml:"responses"`
	}
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	for path, operations := range doc.Paths {
		if isPublicPath(path) {
			continue
		}
		for method, node := range operations {
			if method == "parameters" {
				continue
			}
			var op operation
			require.NoError(t, node.Decode(&op))
			t.Run(method+" "+path, func(t *testing.T) {
				require.Equal(t, "#/components/responses/Unauthorized", op.Responses["401"].Ref)
				if method != "get" && path != "/api/v1/auth/login" {
					require.Equal(t, "#/components/responses/Forbidden", op.Responses["403"].Ref)
				}
			})
		}
	}
	var createModel operation
	node := doc.Paths["/api/v1/models"]["post"]
	require.NoError(t, node.Decode(&createModel))
	for _, status := range []string{"400", "404", "409"} {
		require.Contains(t, createModel.Responses, status)
	}
}
