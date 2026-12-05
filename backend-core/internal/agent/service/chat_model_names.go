package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const logChatModelUnresolved = "agent chat model did not resolve"

// chatModelNames names the model a chat with an Agent uses (RBAC D11), in the order the run uses: the Agent's
// chat.default override, else the org/platform role. It resolves through the same ResolveService as the run, so the
// label and the run cannot disagree. A model that does not resolve (role unassigned, provider off) has no name, and a read
// never fails because of it. One list reads each distinct model once.
type chatModelNames struct {
	ctx    context.Context
	models ModelResolver
	log    *slog.Logger

	byModel     map[uuid.UUID]string
	role        string
	roleChecked bool
}

func newChatModelNames(ctx context.Context, models ModelResolver, log *slog.Logger) *chatModelNames {
	return &chatModelNames{ctx: ctx, models: models, log: log, byModel: map[uuid.UUID]string{}}
}

func (n *chatModelNames) of(agent model.Agent) string {
	if override, ok := agent.ModelOverrides[llmmodel.RoleChatDefault]; ok {
		if name, seen := n.byModel[override]; seen {
			return name
		}
		resolved, err := n.models.ResolveModel(n.ctx, override)
		name := n.nameOf(resolved, err)
		n.byModel[override] = name
		return name
	}
	if !n.roleChecked {
		resolved, err := n.models.Resolve(n.ctx, llmmodel.RoleChatDefault)
		n.role, n.roleChecked = n.nameOf(resolved, err), true
	}
	return n.role
}

func (n *chatModelNames) nameOf(resolved llmmodel.ResolvedModel, err error) string {
	if err != nil {
		n.log.DebugContext(n.ctx, logChatModelUnresolved, slog.String(logging.FieldErrorCode, string(errors.CodeOf(err))))
		return ""
	}
	return resolved.DisplayName
}
