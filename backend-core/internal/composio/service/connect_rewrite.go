package service

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const (
	// uiConnectType is the declarative widget the chat renders as a Connect button (R15).
	uiConnectType = "connect"
	// fallbackToolkit names a link whose toolkit the result does not say.
	fallbackToolkit = "toolkit"
	// connectLinkScheme is the only scheme a connect link may have: the link is an OAuth entry point.
	connectLinkScheme = "https"
	// reasonConnectHost is the details.reason of a link that is not on an allowed host.
	reasonConnectHost = "connect_host"
	// connectModelTextPrefix and connectModelTextSuffix are all the model learns: the URL is a temporary auth
	// capability and stays with the user.
	connectModelTextPrefix = "A connection link was shown to the user for "
	// connectModelTextSuffix also forbids writing a link: live, a free model invented a generic connect.composio.dev URL in
	// its answer, which the user could mistake for the real (hidden) link.
	connectModelTextSuffix = "; continue after they connect. Never write a connection link in your answer; tell the user to use the connect button shown with this result."
	// messageConnectHost is the tool message when a link is refused; it names no URL.
	messageConnectHost = "The connection link was refused because it is not on an allowed Composio host."
	// unparsableHost stands for a link whose host cannot be read.
	unparsableHost = "unparsable"
)

// urlPattern finds absolute URLs in prose, whatever the scheme: a scheme other than https is refused later, not skipped.
var urlPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>)\]]+`)

// connectLinkKeys matches the field names a connect (OAuth entry) link may sit under, compared lower-case. Any other URL in
// a result (an account's html_url, an avatar) is ordinary tool data: it grants no capability, so it is left alone and
// may reach the model. Only a text item's prose (proseKey) is still scanned, because a link written into prose has no key.
var connectLinkKeys = regexp.MustCompile(`redirect|connect|oauth|authori[sz]|auth_?url|login|signin|link`)

// isConnectKey is true for a text item's prose or a field whose name suggests a connect link (substring match, so an
// unexpected name such as connection_link still fails closed).
func isConnectKey(field string) bool {
	return field == proseKey || connectLinkKeys.MatchString(strings.ToLower(field))
}

// onAllowedHost says whether a URL is on a connect host; scheme and credentials are checked later by allowedLink.
func onAllowedHost(raw string, allowedHosts []string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && slices.Contains(allowedHosts, strings.ToLower(parsed.Host))
}

// proseKey is the field of an MCP text content item; its value is free text, not a keyed field.
const proseKey = "text"

// toolkitKeys are the fields next to a link that name its toolkit.
var toolkitKeys = []string{"toolkit", "toolkit_slug", "slug"}

// envelopeKeys wrap the per-toolkit entries and are never a toolkit name themselves.
var envelopeKeys = []string{"data", "result", "results", "response", "connections", "accounts", "items", "content"}

type connectLink struct {
	toolkit string
	url     string
	// field is the key the link sat under: it says what Composio sent without repeating the link.
	field string
}

// rewriteConnectResult applies R13 to the result of COMPOSIO_MANAGE_CONNECTIONS. A link in the result (a URL under a
// connect-link key, or in a text item's prose) is moved out of the model text into the UI output as `{ui:{type:connect,...}}` with expiresAt =
// now + ttl; the model text only says a link was shown. A result without a link (including an ACTIVE account whose info
// carries other URLs) is returned unchanged. A link that is
// not https on an allowed host replaces the whole result by a tool failure (reason connect_host): the model then sees
// no part of the original text either. The URL is never written to the error, so nothing downstream can log it.
func rewriteConnectResult(result mcpx.CallResult, now time.Time, ttl time.Duration, allowedHosts []string) (mcpx.CallResult, error) {
	var tree any
	if err := json.Unmarshal(result.UIOutput, &tree); err != nil {
		return result, nil
	}
	var links []connectLink
	collectLinks(tree, fallbackToolkit, allowedHosts, &links)
	if len(links) == 0 {
		return result, nil
	}
	for _, link := range links {
		if !allowedLink(link.url, allowedHosts) {
			// The host and the field name are not secrets (the path and query are), and they are what makes a refusal diagnosable.
			return mcpx.CallResult{}, errors.ErrMCPToolFailed.WithDetails(map[string]any{
				"toolMessage": messageConnectHost, composiomodel.DetailReason: reasonConnectHost, composiomodel.DetailHost: hostOf(link.url), composiomodel.DetailField: link.field,
			})
		}
	}
	expiresAt := now.Add(ttl).UTC().Format(time.RFC3339)
	widgets := make([]map[string]any, 0, len(links))
	names := make([]string, 0, len(links))
	for _, link := range links {
		widgets = append(widgets, map[string]any{"type": uiConnectType, "toolkit": link.toolkit, "url": link.url, "expiresAt": expiresAt})
		if !slices.Contains(names, link.toolkit) {
			names = append(names, link.toolkit)
		}
	}
	ui := map[string]any{"ui": widgets[0]}
	if len(widgets) > 1 {
		ui["connections"] = widgets
	}
	out, err := json.Marshal(ui)
	if err != nil {
		return mcpx.CallResult{}, errors.ErrMCPToolFailed
	}
	text := connectModelTextPrefix + strings.Join(names, ", ") + connectModelTextSuffix
	return mcpx.CallResult{ModelText: mcpx.OutputOpen + text + mcpx.OutputClose, UIOutput: out}, nil
}

// collectLinks walks the result: hint is the toolkit the enclosing object is keyed by (`results: {github: {...}}`).
func collectLinks(node any, hint string, allowedHosts []string, out *[]connectLink) {
	switch v := node.(type) {
	case map[string]any:
		own := toolkitOf(v, hint)
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if text, isText := v[key].(string); isText {
				collectTextLinks(text, own, key, allowedHosts, out)
				continue
			}
			collectLinks(v[key], childHint(key, own), allowedHosts, out)
		}
	case []any:
		for _, child := range v {
			collectLinks(child, hint, allowedHosts, out)
		}
	}
}

// collectTextLinks reads a string value. Composio answers as MCP text content that holds JSON, so a string that parses
// as a JSON object or array is walked like the rest of the result; any other string contributes its URLs only when it
// sits under a connect-link key or is a text item's prose.
func collectTextLinks(text, toolkit, field string, allowedHosts []string, out *[]connectLink) {
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var inner any
		if json.Unmarshal([]byte(trimmed), &inner) == nil {
			collectLinks(inner, toolkit, allowedHosts, out)
			return
		}
	}
	keyed := isConnectKey(field)
	for _, found := range urlPattern.FindAllString(text, -1) {
		// The key pattern is a guess at Composio's field names, so a link on a connect host is a link under any key.
		if keyed || onAllowedHost(found, allowedHosts) {
			*out = append(*out, connectLink{toolkit: toolkit, url: found, field: field})
		}
	}
}

// toolkitOf is the toolkit an object names itself, else the one it is keyed by.
func toolkitOf(object map[string]any, hint string) string {
	for _, key := range toolkitKeys {
		if name, ok := object[key].(string); ok && composiomodel.ValidToolkitSlug(name) {
			return name
		}
	}
	return hint
}

// childHint is the toolkit a child object belongs to: its own key when that is a toolkit name, else the parent's.
func childHint(key, parent string) string {
	if composiomodel.ValidToolkitSlug(key) && !slices.Contains(envelopeKeys, key) {
		return key
	}
	return parent
}

// hostOf is the host of a link, or a fixed word when it does not parse; never any other part of the URL.
func hostOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return unparsableHost
	}
	return parsed.Host
}

func allowedLink(raw string, allowedHosts []string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != connectLinkScheme || parsed.User != nil {
		return false
	}
	return slices.Contains(allowedHosts, strings.ToLower(parsed.Host))
}
