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
	models ModelResolver
	log    *slog.Logger

	nameByModel  map[uuid.UUID]string
	roleName     string
	roleResolved bool
}

func newChatModelNames(models ModelResolver, log *slog.Logger) *chatModelNames {
	return &chatModelNames{models: models, log: log, nameByModel: map[uuid.UUID]string{}}
}

func (n *chatModelNames) of(ctx context.Context, agent model.Agent) string {
	if override, ok := agent.ModelOverrides[llmmodel.RoleChatDefault]; ok {
		if name, seen := n.nameByModel[override]; seen {
			return name
		}
		resolved, err := n.models.ResolveModel(ctx, override)
		name := n.nameOf(ctx, resolved, err)
		n.nameByModel[override] = name
		return name
	}
	if !n.roleResolved {
		resolved, err := n.models.Resolve(ctx, llmmodel.RoleChatDefault)
		n.roleName, n.roleResolved = n.nameOf(ctx, resolved, err), true
	}
	return n.roleName
}

func (n *chatModelNames) nameOf(ctx context.Context, resolved llmmodel.ResolvedModel, err error) string {
	if err != nil {
		n.log.DebugContext(ctx, logChatModelUnresolved, slog.String(logging.FieldErrorCode, string(errors.CodeOf(err))))
		return ""
	}
	return resolved.DisplayName
}
