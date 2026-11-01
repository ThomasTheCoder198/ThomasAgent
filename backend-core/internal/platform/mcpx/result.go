package mcpx

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	toolMessageMaxRunes = 500
	outputOpen          = "<tool_output>\n"
	outputClose         = "\n</tool_output>"
)

func ConvertResult(result *mcp.CallToolResult, maxChars int) CallResult {
	if result == nil {
		return CallResult{}
	}
	texts := []string{}
	content := []any{}
	for _, item := range result.Content {
		if text, ok := item.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
			content = append(content, map[string]any{"type": "text", "text": text.Text})
		} else {
			content = append(content, omittedContent(item))
		}
	}
	body := strings.Join(texts, "\n")
	ui, _ := json.Marshal(map[string]any{"content": content})
	if result.StructuredContent != nil {
		ui, _ = json.Marshal(result.StructuredContent)
		if len(texts) == 0 {
			body = string(ui)
		}
	}
	message := sanitizeMessage(body)
	if maxChars < 0 {
		maxChars = 0
	}
	runes := []rune(body)
	if len(runes) > maxChars {
		body = string(runes[:maxChars])
	}
	// Keep untrusted text from closing the data delimiter, including mixed-case tags.
	tag := regexp.MustCompile(`(?i)</?tool_output`)
	body = tag.ReplaceAllStringFunc(body, func(value string) string { return "&lt;" + value[1:] })
	return CallResult{ModelText: outputOpen + body + outputClose, UIOutput: ui, IsError: result.IsError, ToolMessage: message}
}

func sanitizeMessage(body string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, body)
	runes := []rune(cleaned)
	if len(runes) > toolMessageMaxRunes {
		runes = runes[:toolMessageMaxRunes]
	}
	return string(runes)
}

func omittedContent(item mcp.Content) map[string]any {
	kind, mime := "unknown", ""
	switch v := item.(type) {
	case *mcp.ImageContent:
		kind, mime = "image", v.MIMEType
	case *mcp.AudioContent:
		kind, mime = "audio", v.MIMEType
	case *mcp.EmbeddedResource:
		kind = "resource"
		if v.Resource != nil {
			mime = v.Resource.MIMEType
		}
	case *mcp.ResourceLink:
		kind, mime = "resource_link", v.MIMEType
	}
	return map[string]any{"type": kind, "mimeType": mime, "omitted": true}
}
