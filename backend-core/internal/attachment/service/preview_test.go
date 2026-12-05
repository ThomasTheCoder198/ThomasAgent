package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

type previewRepo struct {
	repository.AttachmentRepo
	row   model.Attachment
	owner uuid.UUID
}

func (r previewRepo) ConversationRef(context.Context, postgres.DBTX, uuid.UUID) (model.ConversationRef, bool, error) {
	return model.ConversationRef{UserID: r.owner, Channel: "app"}, true, nil
}
func (r previewRepo) Get(context.Context, postgres.DBTX, uuid.UUID, uuid.UUID) (model.Attachment, error) {
	return r.row, nil
}

type previewRagx struct {
	service.RagxAttachments
	calls  int
	status ragx.ChatAttachmentStatus
	err    error
}

func (r *previewRagx) AttachmentStatus(context.Context, uuid.UUID, uuid.UUID) (ragx.ChatAttachment, error) {
	r.calls++
	return ragx.ChatAttachment{Status: r.status}, r.err
}
func (r *previewRagx) AttachmentImage(context.Context, uuid.UUID, uuid.UUID, int64) ([]byte, error) {
	r.calls++
	return []byte("png"), nil
}
func (r *previewRagx) AttachmentContent(context.Context, uuid.UUID, uuid.UUID) (ragx.AttachmentContent, error) {
	r.calls++
	text := "abc\ndefghijk"
	return ragx.AttachmentContent{Mode: "inline", Markdown: &text}, nil
}
func TestPreviewAuthorizationAndReadiness(t *testing.T) {
	for _, tc := range []struct {
		name, media, status string
		other               bool
		upstream, errorWant error
		calls               int
	}{{"owner", "image/png", "ready", false, nil, nil, 2}, {"other", "image/png", "ready", true, nil, errors.ErrConversationNotFound, 0}, {"nonimage", "text/plain", "ready", false, nil, errors.ErrAttachmentFailed, 0}, {"processing", "image/png", "processing", false, nil, errors.ErrAttachmentNotReady, 1}, {"down", "image/png", "ready", false, errors.ErrRagxUnavailable, errors.ErrRagxUnavailable, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			user := uuid.New()
			owner := user
			if tc.other {
				owner = uuid.New()
			}
			row := model.Attachment{ID: uuid.New(), ConversationID: uuid.New(), UserID: owner, MediaType: tc.media, CreatedAt: time.Now()}
			fake := &previewRagx{status: ragx.ChatAttachmentStatus(tc.status), err: tc.upstream}
			s := service.NewAttachmentService(service.Deps{Repo: previewRepo{row: row, owner: owner}, Ragx: fake, Config: config.AttachmentConfig{Retention: time.Hour, ImageMaxBytes: 100, PreviewMaxBytes: 8}})
			ctx := authmiddleware.WithUser(context.Background(), authmodel.User{ID: user})
			image, err := s.Image(ctx, row.ConversationID, row.ID)
			if tc.errorWant != nil {
				require.ErrorIs(t, err, tc.errorWant)
			} else {
				require.NoError(t, err)
				require.Equal(t, []byte("png"), image.Bytes)
			}
			require.Equal(t, tc.calls, fake.calls)
			if tc.name != "nonimage" {
				fake.calls = 0
				preview, err := s.Content(ctx, row.ConversationID, row.ID)
				if tc.errorWant != nil {
					require.ErrorIs(t, err, tc.errorWant)
				} else {
					require.NoError(t, err)
					require.True(t, preview.Truncated)
					require.Equal(t, "abc", *preview.Markdown)
				}
				require.Equal(t, tc.calls, fake.calls)
			}
		})
	}
}

type principalFunc func(context.Context) (membermodel.Principal, error)

func (f principalFunc) Principal(ctx context.Context) (membermodel.Principal, error) { return f(ctx) }

func memberWith(user uuid.UUID, codes ...permission.Code) principalFunc {
	set := permission.Set{}
	for _, code := range codes {
		set[code] = struct{}{}
	}
	return func(context.Context) (membermodel.Principal, error) {
		return membermodel.Principal{UserID: user, Kind: authmodel.KindMember, Permissions: set}, nil
	}
}

// previewOwnedBy is a conversation of someone else's, optionally the platform admin's.
type previewOwnedBy struct {
	previewRepo
	ownerIsAdmin bool
}

func (r previewOwnedBy) ConversationRef(context.Context, postgres.DBTX, uuid.UUID) (model.ConversationRef, bool, error) {
	return model.ConversationRef{UserID: r.owner, Channel: "app", OwnerIsAdmin: r.ownerIsAdmin}, true, nil
}

func TestReadsOfOthersConversations(t *testing.T) {
	reader, creator := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name         string
		principal    service.PrincipalReader
		ownerIsAdmin bool
		want         error
	}{
		{"a reader opens a colleague's image", memberWith(reader, permission.ChatUse, permission.ConversationsRead), false, nil},
		{"without conversations.read it stays hidden", memberWith(reader, permission.ChatUse), false, errors.ErrConversationNotFound},
		{"the admin's conversation stays hidden from a reader", memberWith(reader, permission.ChatUse, permission.ConversationsRead), true, errors.ErrConversationNotFound},
		{"no principal means owner only", nil, false, errors.ErrConversationNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := model.Attachment{ID: uuid.New(), ConversationID: uuid.New(), UserID: creator, MediaType: "image/png", CreatedAt: time.Now()}
			fake := &previewRagx{status: "ready"}
			s := service.NewAttachmentService(service.Deps{Repo: previewOwnedBy{previewRepo{row: row, owner: creator}, tc.ownerIsAdmin}, Ragx: fake, Principals: tc.principal,
				Config: config.AttachmentConfig{Retention: time.Hour, ImageMaxBytes: 100, PreviewMaxBytes: 8}})
			ctx := authmiddleware.WithUser(context.Background(), authmodel.User{ID: reader})
			_, err := s.Image(ctx, row.ConversationID, row.ID)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, fake.calls, "a hidden attachment never reaches ragx")
		})
	}
}

func TestWritesStayOwnerOnlyForAReader(t *testing.T) {
	reader, creator := uuid.New(), uuid.New()
	row := model.Attachment{ID: uuid.New(), ConversationID: uuid.New(), UserID: creator, MediaType: "image/png", CreatedAt: time.Now()}
	fake := &previewRagx{status: "ready"}
	s := service.NewAttachmentService(service.Deps{Repo: previewOwnedBy{previewRepo{row: row, owner: creator}, false}, Ragx: fake,
		Principals: memberWith(reader, permission.ChatUse, permission.ConversationsRead, permission.KnowledgeBasesUpdate),
		Config:     config.AttachmentConfig{Retention: time.Hour, ImageMaxBytes: 100, PreviewMaxBytes: 8}})
	ctx := authmiddleware.WithUser(context.Background(), authmodel.User{ID: reader})

	_, confirmErr := s.Confirm(ctx, row.ConversationID, row.ID)
	_, saveErr := s.SaveToKB(ctx, row.ConversationID, row.ID)
	require.ErrorIs(t, confirmErr, errors.ErrConversationNotFound)
	require.ErrorIs(t, saveErr, errors.ErrConversationNotFound)
	require.ErrorIs(t, s.Delete(ctx, row.ConversationID, row.ID), errors.ErrConversationNotFound)
	require.Zero(t, fake.calls)
}

func TestSaveToKBNeedsChatUse(t *testing.T) {
	user := uuid.New()
	row := model.Attachment{ID: uuid.New(), ConversationID: uuid.New(), UserID: user, MediaType: "image/png", CreatedAt: time.Now()}
	s := service.NewAttachmentService(service.Deps{Repo: previewRepo{row: row, owner: user}, Ragx: &previewRagx{status: "ready"},
		Principals: memberWith(user, permission.KnowledgeBasesUpdate), Config: config.AttachmentConfig{Retention: time.Hour}})
	ctx := authmiddleware.WithUser(context.Background(), authmodel.User{ID: user})

	_, err := s.SaveToKB(ctx, row.ConversationID, row.ID)

	require.ErrorIs(t, err, errors.ErrForbidden)
}
