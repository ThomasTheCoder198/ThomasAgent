package service_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const sixMiB = 6 << 20

var imageID = uuid.MustParse("7a1d5c0e-0000-4000-8000-0000000000b1")

// imageRepo and imageRagx implement only what the image paths of the resolver call; the embedded nil interfaces make
// any other call a loud test failure.
type imageRepo struct {
	repository.AttachmentRepo
	rows []model.Attachment
}

func (r imageRepo) ListByIDs(context.Context, postgres.DBTX, uuid.UUID, []uuid.UUID) ([]model.Attachment, error) {
	return r.rows, nil
}

type imageRagx struct {
	service.RagxAttachments
	image []byte
	reads int
}

func (r *imageRagx) AttachmentStatus(context.Context, uuid.UUID, uuid.UUID) (ragx.ChatAttachment, error) {
	mode := ragx.ChatAttachmentMode(model.ModeImage)
	return ragx.ChatAttachment{Status: "ready", Mode: &mode}, nil
}

func (r *imageRagx) AttachmentImage(_ context.Context, _, _ uuid.UUID, maxBytes int64) ([]byte, error) {
	r.reads++
	if int64(len(r.image)) > maxBytes {
		return nil, errors.ErrAttachmentFailed.WithCause(errors.ErrRagxResponseTooLarge)
	}
	return r.image, nil
}

func newImageResolver(t *testing.T, row model.Attachment, image []byte) (service.AttachmentResolver, *imageRagx) {
	t.Helper()
	fake := &imageRagx{image: image}
	cfg := config.AttachmentConfig{Retention: 720 * time.Hour, ImageMaxBytes: 5 << 20}
	return service.NewAttachmentResolver(nil, imageRepo{rows: []model.Attachment{row}}, fake, cfg, nil), fake
}

func imageRow(visionText *string) model.Attachment {
	return model.Attachment{ID: imageID, ConversationID: uuid.New(), Name: "ảnh.png", MediaType: "image/png", CreatedAt: time.Now(), VisionText: visionText}
}

func TestResolve_OversizedImageFails(t *testing.T) {
	resolver, _ := newImageResolver(t, imageRow(nil), bytes.Repeat([]byte{1}, sixMiB))
	row := imageRow(nil)
	_, err := resolver.LoadImage(context.Background(), row.ConversationID, imageID)
	require.ErrorIs(t, err, errors.ErrAttachmentFailed, "a 6 MB image never reaches a provider")
}

func TestResolve_ImageCarriesTheCachedDescriptionAndNoBytes(t *testing.T) {
	text := "Ảnh chụp hoá đơn."
	row := imageRow(&text)
	resolver, fake := newImageResolver(t, row, []byte("png"))
	got, err := resolver.ResolveForRun(context.Background(), row.ConversationID, []chatmodel.FilePart{{AttachmentID: imageID, Name: row.Name, MediaType: row.MediaType}})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, model.ModeImage, got[0].Mode)
	require.Equal(t, text, got[0].VisionText)
	require.Zero(t, fake.reads, "resolving a run must not read image bytes")
}
