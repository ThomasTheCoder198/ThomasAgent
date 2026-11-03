package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const (
	testLinkTTL  = 10 * time.Minute
	testLinkHost = "connect.composio.dev"
	secretLink   = "https://connect.composio.dev/link/lk_SECRET123"
)

var linkHosts = []string{testLinkHost}

func composioResult(body string) mcpx.CallResult {
	return mcpx.CallResult{ModelText: mcpx.OutputOpen + body + mcpx.OutputClose, UIOutput: json.RawMessage(body)}
}

func TestRewriteConnectResult(t *testing.T) {
	now := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	expires := "2026-11-03T10:10:00Z"
	tests := []struct {
		name     string
		body     string
		hosts    []string
		unchange bool
		// textContent wraps the body the way Composio sends it: as one MCP text item, with no structuredContent.
		textContent bool
		refused     bool
		toolkits    string
		widgets     int
	}{
		{name: "one toolkit", hosts: linkHosts, toolkits: "github", widgets: 1,
			body: `{"successful":true,"data":{"results":{"github":{"status":"initiated","redirect_url":"` + secretLink + `"}}}}`},
		{name: "several toolkits", hosts: linkHosts, toolkits: "github, gmail", widgets: 2,
			body: `{"data":{"results":{"github":{"redirect_url":"` + secretLink + `"},"gmail":{"redirect_url":"https://connect.composio.dev/link/lk_OTHER"}}}}`},
		{name: "toolkit named by a field in a list", hosts: linkHosts, toolkits: "slack", widgets: 1,
			body: `{"data":{"results":[{"toolkit":"slack","redirect_url":"` + secretLink + `"}]}}`},
		{name: "toolkit unknown", hosts: linkHosts, toolkits: "toolkit", widgets: 1,
			body: `{"redirect_url":"` + secretLink + `"}`},
		{name: "foreign host", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"https://evil.example/link/lk_SECRET123"}}}}`},
		{name: "look-alike host", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"https://connect.composio.dev.evil.example/x"}}}}`},
		{name: "user info trick", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"https://connect.composio.dev@evil.example/x"}}}}`},
		{name: "plain http", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"http://connect.composio.dev/link/lk_SECRET123"}}}}`},
		{name: "one good and one foreign link", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"` + secretLink + `"},"gmail":{"redirect_url":"https://evil.example/x"}}}}`},
		{name: "no allowed hosts configured", hosts: nil, refused: true,
			body: `{"data":{"results":{"github":{"redirect_url":"` + secretLink + `"}}}}`},
		{name: "link inside MCP text content that holds JSON", hosts: linkHosts, toolkits: "github", widgets: 1, textContent: true,
			body: `{"successful":true,"data":{"results":{"github":{"status":"initiated","redirect_url":"` + secretLink + `"}}}}`},
		{name: "link in prose of a text item", hosts: linkHosts, toolkits: "toolkit", widgets: 1, textContent: true,
			body: `Open ` + secretLink + ` to connect.`},
		{name: "foreign link in prose of a text item", hosts: linkHosts, refused: true, textContent: true,
			body: `Open https://evil.example/x to connect.`},
		{name: "ACTIVE account with a profile html_url is plain tool data", hosts: linkHosts, unchange: true,
			body: `{"successful":true,"data":{"results":{"github":{"status":"ACTIVE","html_url":"https://github.com/octocat","avatar_url":"https://avatars.githubusercontent.com/u/1"}}}}`},
		{name: "ACTIVE account inside MCP text content", hosts: linkHosts, unchange: true, textContent: true,
			body: `{"data":{"results":{"github":{"status":"ACTIVE","html_url":"https://github.com/octocat"}}}}`},
		{name: "foreign redirect link next to a profile url is refused", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"html_url":"https://github.com/octocat","redirect_url":"https://evil.example/x"}}}}`},
		{name: "good redirect link next to a profile url", hosts: linkHosts, toolkits: "github", widgets: 1,
			body: `{"data":{"results":{"github":{"html_url":"https://github.com/octocat","redirect_url":"` + secretLink + `"}}}}`},
		{name: "camelCase connect key on a foreign host", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"redirectUrl":"https://evil.example/x"}}}}`},
		{name: "link under an unlisted key on the connect host still becomes a widget", hosts: linkHosts, toolkits: "github", widgets: 1,
			body: `{"data":{"results":{"github":{"magic":"` + secretLink + `"}}}}`},
		{name: "link under a plain url key on the connect host still becomes a widget", hosts: linkHosts, toolkits: "github", widgets: 1, textContent: true,
			body: `{"data":{"results":{"github":{"url":"` + secretLink + `"}}}}`},
		{name: "foreign link under an oauth style key is refused", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"oauth_url":"https://evil.example/x"}}}}`},
		{name: "foreign link under a connection key is refused", hosts: linkHosts, refused: true,
			body: `{"data":{"results":{"github":{"connection_link":"https://evil.example/x"}}}}`},
		{name: "empty redirect link is not a link", hosts: linkHosts, unchange: true,
			body: `{"data":{"results":{"github":{"status":"ACTIVE","redirect_url":""}}}}`},
		{name: "no link", hosts: linkHosts, unchange: true,
			body: `{"successful":true,"data":{"results":{"github":{"status":"ACTIVE"}}}}`},
		{name: "not json", hosts: linkHosts, unchange: true, body: `plain text`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := composioResult(tt.body)
			if tt.textContent {
				wrapped, _ := json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": tt.body}}})
				in.UIOutput = wrapped
			}
			if tt.body == "plain text" {
				in.UIOutput = json.RawMessage(`{"content":[{"type":"text","text":"plain text"}]}`)
			}

			got, err := rewriteConnectResult(in, now, testLinkTTL, tt.hosts)

			switch {
			case tt.unchange:
				require.NoError(t, err)
				require.Equal(t, in, got)
			case tt.refused:
				require.ErrorIs(t, err, errors.ErrMCPToolFailed)
				var app *errors.AppError
				require.ErrorAs(t, err, &app)
				require.Equal(t, "connect_host", app.Details["reason"])
				require.Empty(t, got.ModelText)
				require.NotContains(t, err.Error(), "SECRET")
			default:
				require.NoError(t, err)
				require.Equal(t, mcpx.OutputOpen+"A connection link was shown to the user for "+tt.toolkits+"; continue after they connect. Never write a connection link in your answer; tell the user to use the connect button shown with this result."+mcpx.OutputClose, got.ModelText)
				require.False(t, strings.Contains(got.ModelText, "http"))
				var ui struct {
					UI          map[string]any   `json:"ui"`
					Connections []map[string]any `json:"connections"`
				}
				require.NoError(t, json.Unmarshal(got.UIOutput, &ui))
				require.Equal(t, "connect", ui.UI["type"])
				require.Equal(t, expires, ui.UI["expiresAt"])
				require.Contains(t, ui.UI["url"], "https://connect.composio.dev/link/")
				if tt.widgets > 1 {
					require.Len(t, ui.Connections, tt.widgets)
				} else {
					require.Empty(t, ui.Connections)
				}
			}
		})
	}
}

func TestRewriteConnectResult_FirstToolkitOfSeveralIsTheTopLevelWidget(t *testing.T) {
	in := composioResult(`{"data":{"results":{"gmail":{"redirect_url":"https://connect.composio.dev/link/lk_A"},"github":{"redirect_url":"https://connect.composio.dev/link/lk_B"}}}}`)

	got, err := rewriteConnectResult(in, time.Now(), testLinkTTL, linkHosts)

	require.NoError(t, err)
	var ui struct {
		UI map[string]any `json:"ui"`
	}
	require.NoError(t, json.Unmarshal(got.UIOutput, &ui))
	require.Equal(t, "github", ui.UI["toolkit"]) // keys are walked in sorted order, so the widget order is stable
}
