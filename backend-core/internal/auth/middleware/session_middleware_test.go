package middleware

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
)

func TestAuditActorFromContext_NamesTheUserElseTheSystem(t *testing.T) {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")

	require.Equal(t, "user:11111111-2222-3333-4444-555555555555", AuditActorFromContext(WithUser(t.Context(), model.User{ID: id})))
	require.Equal(t, "system", AuditActorFromContext(t.Context()))
}
