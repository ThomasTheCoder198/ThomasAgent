package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	loginPath         = "/login"
	skipMemberGone    = "member_gone"
	skipAlreadyActive = "already_active"
)

type inviteEmailSource struct {
	db       postgres.DBTX
	newRepo  func(postgres.DBTX) repository.MemberRepo
	loginURL string
}

// NewInviteEmailSource adapts membership persistence and templates to the generic mailer.DeliveryHandler pipeline.
func NewInviteEmailSource(db postgres.DBTX, newRepo func(postgres.DBTX) repository.MemberRepo, publicWebURL string) mailer.Source {
	return &inviteEmailSource{
		db:       db,
		newRepo:  newRepo,
		loginURL: strings.TrimRight(publicWebURL, "/") + loginPath,
	}
}

func (s *inviteEmailSource) Load(ctx context.Context, raw []byte) (mailer.Delivery, error) {
	payload, memberID, err := parseInviteEmailPayload(raw)
	if err != nil {
		// A payload nobody can read never improves: final, so it goes straight to the DLQ.
		return mailer.Delivery{}, errors.ErrInternalError.WithCause(errors.ErrInviteEmailPayloadInvalid)
	}
	repo := s.newRepo(s.db)
	member, err := repo.Get(ctx, memberID)
	if stderrors.Is(err, errors.ErrMemberNotFound) {
		return mailer.Delivery{TargetID: memberID.String(), SkipReason: skipMemberGone}, nil
	}
	if err != nil {
		return mailer.Delivery{}, errors.Normalize(err)
	}
	if member.Status == model.StatusActive {
		return mailer.Delivery{TargetID: member.ID.String(), SkipReason: skipAlreadyActive}, nil
	}
	mailContext, err := repo.InviteMailContext(ctx, member.ID)
	if stderrors.Is(err, errors.ErrMemberNotFound) {
		return mailer.Delivery{TargetID: member.ID.String(), SkipReason: skipMemberGone}, nil
	}
	if err != nil {
		return mailer.Delivery{}, errors.Normalize(err)
	}
	rendered, err := model.InviteEmailTemplate.Render(payload.Locale, model.InviteEmailData{
		OrgName:     mailContext.OrgName,
		InviterName: mailContext.InviterName,
		Email:       member.Email,
		LoginURL:    s.loginURL,
		ExpiresAt:   member.InviteExpiresAt,
	})
	if err != nil {
		return mailer.Delivery{}, errors.ErrInternalError.WithCause(err)
	}
	return mailer.Delivery{
		TargetID:      member.ID.String(),
		AlreadyMarked: member.EmailStatus == model.EmailSent,
		Message:       rendered.Message(member.Email),
	}, nil
}

func (s *inviteEmailSource) MarkSent(ctx context.Context, targetID string, sentAt time.Time) error {
	return s.setEmailStatus(ctx, targetID, model.EmailSent, &sentAt)
}

func (s *inviteEmailSource) MarkFailed(ctx context.Context, targetID string) error {
	return s.setEmailStatus(ctx, targetID, model.EmailFailed, nil)
}

func (s *inviteEmailSource) setEmailStatus(ctx context.Context, targetID, status string, sentAt *time.Time) error {
	memberID, err := uuid.Parse(targetID)
	if err != nil {
		return errors.ErrInternalError.WithCause(errors.ErrInviteEmailPayloadInvalid)
	}
	if err := s.newRepo(s.db).SetEmailStatus(ctx, memberID, status, sentAt); err != nil && !stderrors.Is(err, errors.ErrMemberNotFound) {
		return errors.Normalize(err)
	}
	return nil
}

func parseInviteEmailPayload(raw []byte) (model.InviteEmailPayload, uuid.UUID, error) {
	var payload model.InviteEmailPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, uuid.Nil, fmt.Errorf("decode payload: %w", err)
	}
	id, err := uuid.Parse(payload.MemberID)
	if err != nil {
		return payload, uuid.Nil, fmt.Errorf("member id: %w", err)
	}
	return payload, id, nil
}
