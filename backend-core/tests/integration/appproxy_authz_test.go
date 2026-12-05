package integration

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// RBAC B4 (spec §6.3): the proxy path decides the permission, a member of another org learns nothing, and a crafted
// path never matches a weaker rule.
func TestAppProxy_PermissionFollowsThePath(t *testing.T) {
	f := newAuthzFixture(t)
	const kb = "knowledge-bases/kb1"
	chatOnly := f.member(t, "chat-only@example.test", "chat.use", "agents.read", "conversations.read")
	reader := f.member(t, "kb-reader@example.test", "knowledge_bases.read")
	updater := f.member(t, "kb-updater@example.test", "knowledge_bases.update", "debug.update")

	check := func(name string, user uuid.UUID, method, rest string, want int) {
		t.Helper()
		rec := f.call(user, method, proxyPath(f.orgA, rest), "")
		require.Equal(t, want, rec.Code, name)
		if want == http.StatusForbidden {
			require.Equal(t, "FORBIDDEN", codeOf(t, rec), name)
		}
	}
	// chat_only opens a citation but cannot list or change anything.
	check("citation preview", chatOnly, http.MethodGet, kb+"/files/f1/preview", http.StatusOK)
	check("citation download-url", chatOnly, http.MethodGet, kb+"/files/f1/download-url", http.StatusOK)
	check("kb list", chatOnly, http.MethodGet, "knowledge-bases", http.StatusForbidden)
	check("kb file list", chatOnly, http.MethodGet, kb+"/files", http.StatusForbidden)
	check("kb delete file", chatOnly, http.MethodDelete, kb+"/files/f1", http.StatusForbidden)
	check("jobs list", chatOnly, http.MethodGet, "jobs/dead-letters", http.StatusForbidden)
	check("orgs", chatOnly, http.MethodGet, "orgs/"+f.orgA, http.StatusForbidden)
	// knowledge_bases.read lists but does not write.
	check("reader list", reader, http.MethodGet, "knowledge-bases", http.StatusOK)
	check("reader create", reader, http.MethodPost, "knowledge-bases", http.StatusForbidden)
	check("reader delete file", reader, http.MethodDelete, kb+"/files/f1", http.StatusForbidden)
	// update covers uploads and file deletes, not creating or deleting a whole KB.
	check("updater file delete", updater, http.MethodDelete, kb+"/files/f1", http.StatusOK)
	check("updater upload", updater, http.MethodPost, kb+"/uploads", http.StatusOK)
	check("updater kb create", updater, http.MethodPost, "knowledge-bases", http.StatusForbidden)
	check("updater kb delete", updater, http.MethodDelete, kb, http.StatusForbidden)
	check("updater replay", updater, http.MethodPost, "jobs/dead-letters/replay", http.StatusOK)
	check("updater discard", updater, http.MethodDelete, "jobs/dead-letters/s/e1", http.StatusForbidden)
	// A crafted path is judged by where it resolves: traversal to orgs is admin-only.
	check("traversal to orgs", updater, http.MethodGet, "knowledge-bases/x/../../orgs/"+f.orgA, http.StatusForbidden)
	// The admin passes every label; the service (not under test here) still refuses unsafe paths.
	check("admin orgs", f.admin, http.MethodGet, "orgs/"+f.orgA, http.StatusOK)
	check("admin kb list", f.admin, http.MethodGet, "knowledge-bases", http.StatusOK)
	// Another org: NOT_FOUND from membership, never FORBIDDEN, whatever the path.
	rec := f.call(chatOnly, http.MethodGet, proxyPath(f.orgB, "knowledge-bases"), "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "NOT_FOUND", codeOf(t, rec))
	require.NotContains(t, f.logs.String(), "chat-only@example.test", "no email in logs")

	// One refusal, one WARN line: it names the prefix and the missing permission, never the ids of the path.
	f.logs.Reset()
	require.Equal(t, http.StatusForbidden, f.call(reader, http.MethodDelete, proxyPath(f.orgA, kb+"/files/secret-file-id"), "").Code)
	var denied []string
	for _, line := range strings.Split(f.logs.String(), "\n") {
		if strings.Contains(line, "permission denied") {
			denied = append(denied, line)
		}
	}
	require.Len(t, denied, 1)
	require.Contains(t, denied[0], `"level":"WARN"`)
	require.Contains(t, denied[0], `"path_prefix":"knowledge-bases"`)
	require.Contains(t, denied[0], "perm(knowledge_bases.update)")
	require.NotContains(t, f.logs.String(), "secret-file-id")
	require.NotContains(t, f.logs.String(), "kb1")
}
