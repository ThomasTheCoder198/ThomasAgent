package service_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// principalStub is the PrincipalReader the chat service reads the acting principal from.
type principalStub struct{ principal membermodel.Principal }

func (p principalStub) Principal(context.Context) (membermodel.Principal, error) {
	return p.principal, nil
}

func memberWith(t *testing.T, codes ...permission.Code) principalStub {
	t.Helper()
	raw := make([]string, len(codes))
	for i, code := range codes {
		raw[i] = string(code)
	}
	set, err := permission.Normalize(raw)
	require.NoError(t, err)
	return principalStub{membermodel.Principal{UserID: testUserID, Kind: authmodel.KindMember, Permissions: set}}
}

func adminPrincipal() principalStub {
	return principalStub{membermodel.Principal{UserID: testUserID, Kind: authmodel.KindPlatformAdmin}}
}

func newChatServiceFor(f *chatFakes, principal service.PrincipalReader) service.ChatService {
	cfg := testChatConfig()
	cfg.RunDeadline = time.Minute
	return service.NewChatService(service.ChatDeps{
		Checks: f, Store: f, Jobs: f, Stream: f, Control: f, Config: cfg, Principals: principal,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return testNow },
	})
}

func TestChat_MemberModelIDForbidden(t *testing.T) {
	agent := testAgentID
	modelID := uuid.New()

	t.Run("a member naming a model is refused before anything runs", func(t *testing.T) {
		f := &chatFakes{}
		request := submitRequest(&agent)
		request.ModelID = &modelID

		_, err := newChatServiceFor(f, memberWith(t, permission.ChatUse)).Begin(context.Background(), request)

		var refusal *errors.AppError
		require.ErrorAs(t, err, &refusal)
		require.Equal(t, errors.CodeForbidden, refusal.Code)
		require.Equal(t, []map[string]string{{"field": "modelId", "code": "FORBIDDEN"}}, refusal.Details["fields"])
		require.Empty(t, f.steps(), "no check, conversation or run is touched")
	})

	t.Run("a member who sends no model chats with the agent default", func(t *testing.T) {
		f := &chatFakes{}

		_, err := newChatServiceFor(f, memberWith(t, permission.ChatUse)).Begin(context.Background(), submitRequest(&agent))

		require.NoError(t, err)
		require.Nil(t, f.checkedModel, "the run resolves the Agent's own model")
	})

	t.Run("the admin still picks a model", func(t *testing.T) {
		f := &chatFakes{}
		request := submitRequest(&agent)
		request.ModelID = &modelID

		_, err := newChatServiceFor(f, adminPrincipal()).Begin(context.Background(), request)

		require.NoError(t, err)
		require.Equal(t, &modelID, f.checkedModel)
	})
}

func TestBudgetRefusal_MemberSeesScopeOnly(t *testing.T) {
	agent := testAgentID
	exceeded := func() error {
		return errors.ErrBudgetDailyExceeded.WithDetails(map[string]any{
			budgetmodel.DetailScope: budgetmodel.ScopeOrg, "spentUsd": 4.2, "limitUsd": 5.0, "resetsAt": "2026-10-21T00:00:00Z",
		})
	}
	for name, tc := range map[string]struct {
		principal   service.PrincipalReader
		wantDetails map[string]any
	}{
		"member without usage.read": {memberWith(t, permission.ChatUse), map[string]any{budgetmodel.DetailScope: budgetmodel.ScopeOrg}},
		"member with usage.read": {memberWith(t, permission.ChatUse, permission.UsageRead), map[string]any{
			budgetmodel.DetailScope: budgetmodel.ScopeOrg, "spentUsd": 4.2, "limitUsd": 5.0, "resetsAt": "2026-10-21T00:00:00Z"}},
		"admin": {adminPrincipal(), map[string]any{
			budgetmodel.DetailScope: budgetmodel.ScopeOrg, "spentUsd": 4.2, "limitUsd": 5.0, "resetsAt": "2026-10-21T00:00:00Z"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &chatFakes{budgetErr: exceeded()}

			_, err := newChatServiceFor(f, tc.principal).Begin(context.Background(), submitRequest(&agent))

			var refusal *errors.AppError
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, errors.CodeBudgetDailyExceeded, refusal.Code, "the code is kept for everyone")
			require.Equal(t, tc.wantDetails, refusal.Details)
		})
	}
}
