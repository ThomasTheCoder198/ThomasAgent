package orgsql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
)

func TestLive_ExcludesDeletingStatus(t *testing.T) {
	require.Contains(t, orgsql.Live, "'"+string(model.RagxStatusDeleting)+"'")
}
