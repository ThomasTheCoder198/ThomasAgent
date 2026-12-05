package model

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	membershipmw "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

func TestRequiredFor(t *testing.T) {
	const kb = "knowledge-bases/kb1"
	citation := membershipmw.AnyOf(permission.ChatUse, permission.ConversationsRead, permission.KnowledgeBasesRead)
	admin := membershipmw.PlatformAdmin()
	perm := membershipmw.Perm
	for _, tc := range []struct {
		name, method, path string
		want               membershipmw.Label
		known              bool
	}{
		{"kb list", http.MethodGet, "knowledge-bases", perm(permission.KnowledgeBasesRead), true},
		{"kb get", http.MethodGet, kb, perm(permission.KnowledgeBasesRead), true},
		{"kb head", http.MethodHead, kb, perm(permission.KnowledgeBasesRead), true},
		{"kb files list", http.MethodGet, kb + "/files", perm(permission.KnowledgeBasesRead), true},
		{"citation preview", http.MethodGet, kb + "/files/f1/preview", citation, true},
		{"citation download-url", http.MethodGet, kb + "/files/f1/download-url", citation, true},
		{"citation preview needs GET", http.MethodHead, kb + "/files/f1/preview", perm(permission.KnowledgeBasesRead), true},
		{"preview of something else", http.MethodGet, kb + "/sources/s1/preview", perm(permission.KnowledgeBasesRead), true},
		{"deeper preview", http.MethodGet, kb + "/files/f1/preview/x", perm(permission.KnowledgeBasesRead), true},
		{"kb create", http.MethodPost, "knowledge-bases", perm(permission.KnowledgeBasesCreate), true},
		{"kb delete", http.MethodDelete, kb, perm(permission.KnowledgeBasesDelete), true},
		{"kb rename", http.MethodPatch, kb, perm(permission.KnowledgeBasesUpdate), true},
		{"kb upload", http.MethodPost, kb + "/uploads", perm(permission.KnowledgeBasesUpdate), true},
		{"kb confirm", http.MethodPost, kb + "/files/f1/confirm", perm(permission.KnowledgeBasesUpdate), true},
		{"kb retry", http.MethodPost, kb + "/files/f1/retry", perm(permission.KnowledgeBasesUpdate), true},
		{"kb file delete", http.MethodDelete, kb + "/files/f1", perm(permission.KnowledgeBasesUpdate), true},
		{"kb source delete", http.MethodDelete, kb + "/sources/s1", perm(permission.KnowledgeBasesUpdate), true},
		{"kb put", http.MethodPut, kb + "/x", perm(permission.KnowledgeBasesUpdate), true},
		{"kb options", http.MethodOptions, kb, admin, false},
		{"jobs list", http.MethodGet, "jobs/dead-letters", perm(permission.DebugRead), true},
		{"jobs summary", http.MethodGet, "jobs/ingest-summary", perm(permission.DebugRead), true},
		{"jobs replay", http.MethodPost, "jobs/dead-letters/replay", perm(permission.DebugUpdate), true},
		{"jobs discard", http.MethodDelete, "jobs/dead-letters/s/e1", perm(permission.DebugDelete), true},
		{"jobs other write", http.MethodPost, "jobs/dead-letters", admin, false},
		{"jobs patch", http.MethodPatch, "jobs/dead-letters/replay", admin, false},
		{"orgs", http.MethodGet, "orgs/x", admin, false},
		{"orgs write", http.MethodPost, "orgs/x/provision", admin, false},
		{"unknown prefix", http.MethodGet, "admin/settings", admin, false},
		{"empty path", http.MethodGet, "", admin, false},
		{"prefix case differs", http.MethodGet, "Knowledge-Bases", admin, false},
		// A crafted path is judged on what it resolves to, never on its first segment.
		{"traversal to orgs", http.MethodGet, "knowledge-bases/x/../../orgs", admin, false},
		{"traversal above root", http.MethodGet, "knowledge-bases/../../../orgs/x", admin, false},
		{"traversal from jobs to orgs", http.MethodPost, "jobs/../orgs/x", admin, false},
		{"traversal into kb write", http.MethodGet, "jobs/../knowledge-bases/kb1/files/f1/preview", citation, true},
		{"traversal cannot turn delete into update", http.MethodDelete, "knowledge-bases/kb1/files/../..", perm(permission.KnowledgeBasesUpdate), true},
		{"traversal lands on kb collection", http.MethodPost, "knowledge-bases/kb1/..", perm(permission.KnowledgeBasesCreate), true},
		{"duplicate slashes", http.MethodGet, "//orgs//x", admin, false},
		{"duplicate slashes kb", http.MethodDelete, "knowledge-bases//kb1//files//f1", perm(permission.KnowledgeBasesUpdate), true},
		{"dot segments", http.MethodGet, "./orgs/./x", admin, false},
		{"leading slash", http.MethodGet, "/knowledge-bases", perm(permission.KnowledgeBasesRead), true},
		{"decoded once only", http.MethodGet, "knowledge-bases/%2e%2e/orgs", perm(permission.KnowledgeBasesRead), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, known := RequiredFor(tc.method, tc.path)
			require.Equal(t, tc.want.String(), got.String())
			require.Equal(t, tc.known, known)
		})
	}
}

func TestPrefixOf(t *testing.T) {
	require.Equal(t, "orgs", PrefixOf("knowledge-bases/x/../../orgs/secret-id"))
	require.Equal(t, "knowledge-bases", PrefixOf("/knowledge-bases/kb1"))
	require.Equal(t, "", PrefixOf("/"))
}
