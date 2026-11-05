package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

// widgetRequest is what the public chat service hands ChatService: the ids come from the token, the visitor owns it.
func widgetRequest(conversation uuid.UUID) model.ChatRequest {
	widget, agent := testWidgetID, testAgentID
	return model.ChatRequest{
		ConversationID: conversation, AgentID: &agent, WidgetID: &widget, VisitorID: testVisitorID, Channel: model.ChannelWidget,
		Trigger: model.TriggerSubmit, Lang: errors.LangEN,
		Message: model.UserMessage{ID: "u-1", Text: "Xin chào", Parts: []byte(`[{"type":"text","text":"Xin chào"}]`)},
	}
}

func TestWidgetBegin_WithoutAConversationStartsOneUnderAServerMadeID(t *testing.T) {
	f := &chatFakes{}

	started, err := newChatService(f).Begin(context.Background(), widgetRequest(uuid.Nil))

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepCheck, stepBegin, stepPublish}, f.steps(), "no EnsureConversation: a visitor never creates under an id they chose")
	require.True(t, f.begun.CreateConversation)
	require.NotEqual(t, uuid.Nil, f.begun.ConversationID)
	require.Equal(t, f.begun.ConversationID, started.ConversationID, "the frame learns the id from the response")
	require.Equal(t, testAgentID, f.begun.AgentID, "the widget's Agent")
	require.Nil(t, f.begun.RequestedModelID)
}

func TestWidgetBegin_AVisitorsOwnConversationContinues(t *testing.T) {
	widget := testWidgetID
	f := &chatFakes{conversation: convmodel.Conversation{ID: testConversationID, AgentID: testAgentID, Channel: convmodel.ChannelWidget, WidgetID: &widget, VisitorID: testVisitorID}}

	started, err := newChatService(f).Begin(context.Background(), widgetRequest(testConversationID))

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepEnsure, stepCheck, stepBegin, stepPublish}, f.steps())
	require.False(t, f.begun.CreateConversation)
	require.Equal(t, testConversationID, f.begun.ConversationID)
	require.Equal(t, testConversationID, started.ConversationID)
}

func TestWidgetBegin_AnotherVisitorsOrAMissingConversationIsNotFoundAndStartsNothing(t *testing.T) {
	f := &chatFakes{ensureErr: errors.ErrConversationNotFound}

	_, err := newChatService(f).Begin(context.Background(), widgetRequest(testConversationID))

	require.ErrorIs(t, err, errors.ErrConversationNotFound)
	require.Equal(t, []string{stepValidate, stepEnsure}, f.steps(), "no run, no job, and no conversation under the given id")
}

func TestWidgetBegin_AConversationOfAnotherAgentOrChannelIsNotFound(t *testing.T) {
	for name, row := range map[string]convmodel.Conversation{
		"another agent": {ID: testConversationID, AgentID: uuid.New(), Channel: convmodel.ChannelWidget},
		"app channel":   {ID: testConversationID, AgentID: testAgentID, Channel: convmodel.ChannelApp},
	} {
		t.Run(name, func(t *testing.T) {
			f := &chatFakes{conversation: row}
			_, err := newChatService(f).Begin(context.Background(), widgetRequest(testConversationID))
			require.ErrorIs(t, err, errors.ErrConversationNotFound)
			require.NotContains(t, f.steps(), stepBegin)
		})
	}
}

func TestWidgetBegin_RunsAsTheVisitor(t *testing.T) {
	var seen visitorctx.Visitor
	f := &chatFakes{}
	f.visitorSeen = func(ctx context.Context) { seen, _ = visitorctx.From(ctx) }

	_, err := newChatService(f).Begin(context.Background(), widgetRequest(uuid.Nil))

	require.NoError(t, err)
	require.Equal(t, visitorctx.Visitor{ID: testVisitorID, WidgetID: testWidgetID}, seen, "BeginRun sees the visitor in its context")
}

func TestWidgetBegin_AnIncompleteWidgetRequestIsAnInternalError(t *testing.T) {
	f := &chatFakes{}
	request := widgetRequest(uuid.Nil)
	request.VisitorID = ""

	_, err := newChatService(f).Begin(context.Background(), request)

	require.ErrorIs(t, err, errors.ErrInternalError)
	require.Empty(t, f.steps())
}

func TestWidgetValidate_OnlyAPlainSubmitWithTheAgentsOwnModel(t *testing.T) {
	h := newHarness(t)
	svc := h.service(t)
	require.NoError(t, svc.Validate(widgetRequest(uuid.Nil)))

	regenerate := widgetRequest(uuid.Nil)
	regenerate.Trigger, regenerate.MessageID = model.TriggerRegenerate, "a-1"
	require.ErrorIs(t, svc.Validate(regenerate), errors.ErrValidationFailed)

	continuation := widgetRequest(uuid.Nil)
	continuation.Continuation = &model.Continuation{AssistantMessageID: "a-1"}
	require.ErrorIs(t, svc.Validate(continuation), errors.ErrValidationFailed)

	picked := widgetRequest(uuid.Nil)
	modelID := uuid.New()
	picked.ModelID = &modelID
	require.ErrorIs(t, svc.Validate(picked), errors.ErrValidationFailed)
}
