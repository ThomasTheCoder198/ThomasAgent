package service

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type stubMemberRepo struct {
	getFn        func(context.Context, uuid.UUID) (model.Member, error)
	mailCtxFn    func(context.Context, uuid.UUID) (model.InviteMailContext, error)
	setStatusFn  func(context.Context, uuid.UUID, string, *time.Time) error
	statusCalled string
	statusSentAt *time.Time
}

func (r *stubMemberRepo) List(context.Context, string, pagination.Params) ([]model.Member, error) {
	return nil, nil
}
func (r *stubMemberRepo) Get(ctx context.Context, id uuid.UUID) (model.Member, error) {
	return r.getFn(ctx, id)
}
func (r *stubMemberRepo) GetForUpdate(context.Context, uuid.UUID) (model.Member, error) {
	return model.Member{}, nil
}
func (r *stubMemberRepo) Insert(context.Context, model.Member) (model.Member, error) {
	return model.Member{}, nil
}
func (r *stubMemberRepo) UpdatePermissions(context.Context, uuid.UUID, []string) (model.Member, error) {
	return model.Member{}, nil
}
func (r *stubMemberRepo) Delete(context.Context, uuid.UUID) error { return nil }
func (r *stubMemberRepo) SetEmailStatus(ctx context.Context, id uuid.UUID, status string, sentAt *time.Time) error {
	r.statusCalled = status
	r.statusSentAt = sentAt
	if r.setStatusFn != nil {
		return r.setStatusFn(ctx, id, status, sentAt)
	}
	return nil
}
func (r *stubMemberRepo) InviteMailContext(ctx context.Context, id uuid.UUID) (model.InviteMailContext, error) {
	return r.mailCtxFn(ctx, id)
}
func (r *stubMemberRepo) RenewInvite(context.Context, uuid.UUID, time.Time, string) (model.Member, error) {
	return model.Member{}, nil
}
func (r *stubMemberRepo) FindMembershipsAcrossTenants(context.Context, uuid.UUID) ([]model.Member, error) {
	return nil, nil
}
func (r *stubMemberRepo) FindActiveMembershipAcrossTenants(context.Context, string, uuid.UUID) (model.Member, bool, error) {
	return model.Member{}, false, nil
}
func (r *stubMemberRepo) FindInvitesAcrossTenants(context.Context, string) ([]model.Member, error) {
	return nil, nil
}
func (r *stubMemberRepo) ActivateInvitesAcrossTenants(context.Context, string, uuid.UUID, time.Time) (int, error) {
	return 0, nil
}
func (r *stubMemberRepo) CountMembershipsAcrossTenants(context.Context, uuid.UUID) (int, error) {
	return 0, nil
}
func (r *stubMemberRepo) LockUser(context.Context, uuid.UUID) error { return nil }
func (r *stubMemberRepo) DeleteUserSessions(context.Context, uuid.UUID) (int64, error) {
	return 0, nil
}
func (r *stubMemberRepo) ClearUserGoogleSub(context.Context, uuid.UUID) error { return nil }

func TestInviteEmailSource_LoadSkipAndMark(t *testing.T) {
	id := uuid.New()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	repo := &stubMemberRepo{
		getFn: func(_ context.Context, _ uuid.UUID) (model.Member, error) {
			return model.Member{
				ID: id, Email: "invited@example.test", Status: model.StatusInvited,
				InviteExpiresAt: now.Add(24 * time.Hour), EmailStatus: model.EmailPending,
			}, nil
		},
		mailCtxFn: func(_ context.Context, _ uuid.UUID) (model.InviteMailContext, error) {
			return model.InviteMailContext{OrgName: "Acme", InviterName: "Alice"}, nil
		},
	}
	src := NewInviteEmailSource(nil, func(postgres.DBTX) repository.MemberRepo { return repo }, "https://app.example.test/")

	d, err := src.Load(t.Context(), []byte(`{"memberId":"`+id.String()+`","locale":"en"}`))
	require.NoError(t, err)
	require.Equal(t, id.String(), d.TargetID)
	require.Empty(t, d.SkipReason)
	require.False(t, d.AlreadyMarked)
	require.Equal(t, "invited@example.test", d.Message.To)
	require.Contains(t, d.Message.Text, "https://app.example.test/login")

	require.NoError(t, src.MarkSent(t.Context(), id.String(), now))
	require.Equal(t, model.EmailSent, repo.statusCalled)
	require.Equal(t, &now, repo.statusSentAt)

	require.NoError(t, src.MarkFailed(t.Context(), id.String()))
	require.Equal(t, model.EmailFailed, repo.statusCalled)
	require.Nil(t, repo.statusSentAt)

	// Invalid payload returns ErrInviteEmailPayloadInvalid.
	_, err = src.Load(t.Context(), []byte(`{"memberId":"bad"}`))
	require.ErrorIs(t, err, errors.ErrInviteEmailPayloadInvalid)

	// Active or gone member skips cleanly.
	repo.getFn = func(_ context.Context, _ uuid.UUID) (model.Member, error) {
		return model.Member{ID: id, Status: model.StatusActive}, nil
	}
	d, err = src.Load(t.Context(), []byte(`{"memberId":"`+id.String()+`","locale":"vi"}`))
	require.NoError(t, err)
	require.Equal(t, skipAlreadyActive, d.SkipReason)

	repo.getFn = func(_ context.Context, _ uuid.UUID) (model.Member, error) {
		return model.Member{}, errors.ErrMemberNotFound
	}
	d, err = src.Load(t.Context(), []byte(`{"memberId":"`+id.String()+`","locale":"vi"}`))
	require.NoError(t, err)
	require.Equal(t, skipMemberGone, d.SkipReason)

	// Concurrent delete during MarkSent/MarkFailed is a no-op; other errors propagate.
	repo.setStatusFn = func(context.Context, uuid.UUID, string, *time.Time) error { return errors.ErrMemberNotFound }
	require.NoError(t, src.MarkSent(t.Context(), id.String(), now))
	repo.setStatusFn = func(context.Context, uuid.UUID, string, *time.Time) error { return stderrors.New("db down") }
	require.ErrorIs(t, src.MarkFailed(t.Context(), id.String()), errors.ErrInternalError)
}
