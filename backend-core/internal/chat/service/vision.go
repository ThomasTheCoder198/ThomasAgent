package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	imageMediaPrefix = "image/"
	dataURLFormat    = "data:%s;base64,%s"

	logImageUnreadable = "chat image unreadable"
	fieldAttachmentID  = "attachment_id"
)

// nativeImages is R8: an image goes to the model as a media part when the policy allows and the answering model can see.
// always_extract describes every image, even for a model that sees. Every chat adapter (compat, OpenRouter, Anthropic,
// Google) sends media parts (genkitx image_parts_test.go), so the provider kind needs no check here.
func nativeImages(policy agentmodel.AttachmentPolicy, m llmmodel.ResolvedModel) bool {
	return policy != agentmodel.AttachmentPolicyAlwaysExtract && slices.Contains(m.Capabilities, llmmodel.CapabilityVision)
}

// hasImage reports whether any part is an image, by the media type core stored at presign.
func hasImage(files []model.FilePart) bool {
	return slices.ContainsFunc(files, func(f model.FilePart) bool { return strings.HasPrefix(f.MediaType, imageMediaPrefix) })
}

// CheckImages is the pre-run half of R8: a new image must be readable, natively by the model that will answer or through
// the vision role, or the submit is refused before a run exists.
func (s *RunServiceImpl) CheckImages(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID, files []model.FilePart) error {
	if !hasImage(files) {
		return nil
	}
	agent, err := s.deps.Agents.Get(ctx, agentID)
	if err != nil {
		return err
	}
	resolved, _, err := s.chatModel(ctx, agent, requestedModelID)
	if err != nil {
		return err
	}
	if nativeImages(agent.AttachmentPolicy, resolved) {
		return nil
	}
	if s.deps.Vision == nil {
		return errors.ErrAttachmentVisionUnavailable
	}
	return s.deps.Vision.CheckAvailable(ctx, visionPin(agent))
}

func visionPin(agent agentmodel.Agent) *uuid.UUID {
	if id, ok := agent.ModelOverrides[llmmodel.RoleVision]; ok {
		return &id
	}
	return nil
}

// hasNativeImage is true once the prompt carries an image part for the answering model.
func (r *run) hasNativeImage() bool { return r.attachments != nil && r.attachments.native }

// imagePart is one image of the prompt: a media part for a model that sees, else the vision role's description. A
// failure is a text notice and a warning, never a run failure: an image stays in the history, so one that cannot be
// read now (changed policy, lost role, provider down) must not break every later turn.
func (r *run) imagePart(ctx context.Context, state *attachmentContext, a attachmentmodel.ResolvedAttachment) (*ai.Part, error) {
	state.images++
	if nativeImages(r.agent.AttachmentPolicy, r.resolved) {
		image, err := r.svc.deps.Attachments.LoadImage(ctx, r.in.Run.ConversationID, a.ID)
		if err != nil {
			return r.imageNotice(a, err), nil
		}
		state.native = true
		return ai.NewMediaPart(a.MediaType, fmt.Sprintf(dataURLFormat, a.MediaType, base64.StdEncoding.EncodeToString(image))), nil
	}
	text := a.VisionText
	if text == "" {
		described, err := r.describeImage(ctx, a)
		if err != nil {
			return r.imageNotice(a, err), nil
		}
		text = described
	}
	return ai.NewTextPart(fmt.Sprintf(imageDescribedFormat, a.Name, text)), nil
}

func (r *run) describeImage(ctx context.Context, a attachmentmodel.ResolvedAttachment) (string, error) {
	if r.svc.deps.Vision == nil {
		return "", errors.ErrAttachmentVisionUnavailable
	}
	runID := r.in.Run.ID
	return r.svc.deps.Vision.Describe(ctx, attachmentmodel.DescribeInput{
		Attachment: a, ConversationID: r.in.Run.ConversationID, RunID: &runID, ModelOverride: visionPin(r.agent)})
}

func (r *run) imageNotice(a attachmentmodel.ResolvedAttachment, err error) *ai.Part {
	r.svc.deps.Log.WarnContext(r.ctx, logImageUnreadable, logging.FieldRunID, r.in.Run.ID, fieldAttachmentID, a.ID, logging.FieldErrorCode, codeOf(err))
	return ai.NewTextPart(fmt.Sprintf(imagePlaceholderText, a.Name))
}
