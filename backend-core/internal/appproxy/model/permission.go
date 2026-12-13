package model

import (
	"net/http"
	"strings"

	membershipmw "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// Groups whose paths have a shape of their own (spec §6.3). The other groups of permission.AppProxyGroups get the
// plain method rule.
var (
	groupKnowledgeBases = permission.GroupOf(permission.KnowledgeBasesRead)
	groupDebug          = permission.GroupOf(permission.DebugRead)
)

const (
	pathSeparator  = "/"
	currentSegment = "."
	parentSegment  = ".."
)

// Path shapes of the rules below, counted in segments after normalization.
const (
	kbCollectionSegments = 1 // knowledge-bases
	kbItemSegments       = 2 // knowledge-bases/{kbId}
	kbFilesSegmentIndex  = 2 // knowledge-bases/{kbId}/files/...
	kbFilesSegment       = "files"
	kbCitationSegments   = 5 // knowledge-bases/{kbId}/files/{fileId}/preview|download-url
	replaySegment        = "replay"
)

// citationActions open a cited file; chat members need them without the Knowledge Base permission.
var citationActions = []string{"preview", "download-url"}

// NormalizeAppPath is the path the permission decision is made on: duplicate slashes collapsed, "." dropped and
// ".." resolved (never above the root), so "knowledge-bases/x/../../orgs" is judged as "orgs". gin has already
// URL-decoded the path once; the service refuses what is still not canonical before anything is forwarded.
func NormalizeAppPath(raw string) []string {
	segments := make([]string, 0)
	for _, segment := range strings.Split(raw, pathSeparator) {
		switch segment {
		case "", currentSegment:
		case parentSegment:
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
		default:
			segments = append(segments, segment)
		}
	}
	return segments
}

// PrefixOf is the first segment of the normalized path: the only part of it safe to log (no ids).
func PrefixOf(path string) string {
	if segments := NormalizeAppPath(path); len(segments) > 0 {
		return segments[0]
	}
	return ""
}

// RequiredFor says which label a proxied call needs. The bool is true when the prefix is in
// permission.AppProxyGroups and the method and shape have a rule; otherwise the label is PlatformAdmin (the
// unknown prefix of spec §6.3, and every shape the spec does not name), so a new ragx route is never open by accident.
func RequiredFor(method, path string) (membershipmw.Label, bool) {
	segments := NormalizeAppPath(path)
	if len(segments) == 0 {
		return membershipmw.PlatformAdmin(), false
	}
	group, ok := permission.AppProxyGroups[segments[0]]
	if !ok {
		return membershipmw.PlatformAdmin(), false
	}
	if group == groupKnowledgeBases && isCitationOpen(method, segments) {
		return membershipmw.AnyOf(permission.ChatUse, permission.ConversationsRead, permission.KnowledgeBasesRead), true
	}
	action, ok := actionFor(group, method, segments)
	if !ok {
		return membershipmw.PlatformAdmin(), false
	}
	return membershipmw.Perm(permission.Compose(group, action)), true
}

func isCitationOpen(method string, segments []string) bool {
	if method != http.MethodGet || len(segments) != kbCitationSegments || segments[kbFilesSegmentIndex] != kbFilesSegment {
		return false
	}
	last := segments[len(segments)-1]
	for _, action := range citationActions {
		if last == action {
			return true
		}
	}
	return false
}

func actionFor(group, method string, segments []string) (string, bool) {
	if method == http.MethodGet || method == http.MethodHead {
		return permission.ActionRead, true
	}
	switch group {
	case groupKnowledgeBases:
		return knowledgeBaseWriteAction(method, segments)
	case groupDebug:
		return debugWriteAction(method, segments)
	default:
		return "", false
	}
}

func knowledgeBaseWriteAction(method string, segments []string) (string, bool) {
	switch {
	case method == http.MethodPost && len(segments) == kbCollectionSegments:
		return permission.ActionCreate, true
	case method == http.MethodDelete && len(segments) == kbItemSegments:
		return permission.ActionDelete, true
	case isWriteMethod(method):
		return permission.ActionUpdate, true
	default:
		return "", false
	}
}

func debugWriteAction(method string, segments []string) (string, bool) {
	switch {
	case method == http.MethodDelete:
		return permission.ActionDelete, true
	case method == http.MethodPost && segments[len(segments)-1] == replaySegment:
		return permission.ActionUpdate, true
	default:
		return "", false
	}
}

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// AppProxyLabel is the label of the generic app route: the permission is decided per request from the proxied path.
func AppProxyLabel() membershipmw.Label {
	return membershipmw.AppProxy(PathParamAppPath, func(method, path string) (membershipmw.Label, string) {
		label, _ := RequiredFor(method, path)
		return label, PrefixOf(path)
	})
}
