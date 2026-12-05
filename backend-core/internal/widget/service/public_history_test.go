package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

type ownedHistoryRepo struct {
	repository.VisitorRepo
	org          string
	widget       uuid.UUID
	visitor      string
	conversation uuid.UUID
}

func (r ownedHistoryRepo) Transcript(ctx context.Context, _ postgres.DBTX, widget uuid.UUID, visitor string, session *uuid.UUID, conversation uuid.UUID) (model.VisitorTranscript, error) {
	// The public routes always scope by the token's page session.
	if session == nil {
		return model.VisitorTranscript{}, errors.ErrInternalError
	}
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.VisitorTranscript{}, err
	}
	if org != r.org || widget != r.widget || visitor != r.visitor || conversation != r.conversation {
		return model.VisitorTranscript{}, errors.ErrConversationNotFound
	}
	return model.VisitorTranscript{}, nil
}

func TestPublicHistory_OtherVisitorOrgAndWidgetAreNotFound(t *testing.T) {
	agent, widget, conversation := uuid.New(), uuid.New(), uuid.New()
	repo := ownedHistoryRepo{org: "org-a", widget: widget, visitor: "visitor-a", conversation: conversation}
	svc := NewVisitorService(VisitorServiceParams{Widgets: &fakeRepo{widgets: map[uuid.UUID]model.Widget{agent: {ID: widget, AgentID: agent}}}, Visitors: repo})
	for _, test := range []struct {
		name, org, visitor string
		widget             uuid.UUID
	}{{"visitor", "org-a", "visitor-b", widget}, {"org", "org-b", "visitor-a", widget}, {"widget", "org-a", "visitor-a", uuid.New()}} {
		t.Run(test.name, func(t *testing.T) {
			ctx := tenant.WithID(t.Context(), test.org)
			claims := model.VisitorClaims{TenantID: test.org, AgentID: agent, WidgetID: test.widget, VisitorID: test.visitor}
			_, err := svc.PublicTranscript(ctx, claims, conversation)
			require.ErrorIs(t, err, errors.ErrConversationNotFound)
			_, err = svc.PublicMessages(ctx, claims, conversation, pagination.Params{Limit: 2})
			require.ErrorIs(t, err, errors.ErrConversationNotFound)
		})
	}
}
