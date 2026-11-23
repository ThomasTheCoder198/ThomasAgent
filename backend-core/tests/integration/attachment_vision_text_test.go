package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	attachmentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// SetVisionText caches the first description of an image and never overwrites it; another tenant's call finds nothing.
func TestAttachmentRepo_VisionTextIsCachedOnceAndScopedToTheTenant(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	user := seedUser(t, pool, "owner@test.local")
	conversation := uuid.New()
	id, err := insertAttachmentRow(ctx, pool, "org-a", conversation, user)
	require.NoError(t, err)
	repo := attachmentrepository.NewAttachmentRepo()
	read := func() *string {
		row, err := repo.Get(tenant.WithID(ctx, "org-a"), pool, conversation, id)
		require.NoError(t, err)
		return row.VisionText
	}
	require.Nil(t, read())

	require.NoError(t, repo.SetVisionText(tenant.WithID(ctx, "org-b"), pool, conversation, id, "của org khác"))
	require.Nil(t, read(), "another tenant cannot write the description (rule 11)")

	require.NoError(t, repo.SetVisionText(tenant.WithID(ctx, "org-a"), pool, conversation, id, "Hoá đơn điện."))
	require.NoError(t, repo.SetVisionText(tenant.WithID(ctx, "org-a"), pool, conversation, id, "mô tả thứ hai"))
	require.Equal(t, "Hoá đơn điện.", *read(), "the first description stays")
}
