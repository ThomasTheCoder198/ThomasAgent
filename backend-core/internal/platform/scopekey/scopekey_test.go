package scopekey_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/scopekey"
)

func TestIs_IgnoresCase(t *testing.T) {
	for _, key := range []string{"kbId", "KB_ID", "orgId", "Org_Id", "tenantId", "TENANT_ID"} {
		require.True(t, scopekey.Is(key), key)
	}
	for _, key := range []string{"query", "fileId", "kb", ""} {
		require.False(t, scopekey.Is(key), key)
	}
}
