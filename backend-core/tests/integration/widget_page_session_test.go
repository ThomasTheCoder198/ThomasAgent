package integration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	pageSessionVisitor = "vis_0123456789abcdefghijkl"
	pageSessionPath    = "/public/v1/widgets/test/conversations"
	tokenThisPage      = "this-page"
	tokenNextPage      = "next-page"
)

// TestWidgetPublic_ConversationsOnlyFromThisPageSession: the same visitor under a new pageSessionId sees an empty list
// and a 404 for the id the earlier page opened, whether the row carries the old sid or none (rows from before sessions).
func TestWidgetPublic_ConversationsOnlyFromThisPageSession(t *testing.T) {
	f := newWidgetAPIFixture(t)
	created := decodeData[map[string]any](t, send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA, ""), widgetBody(""), nil))
	widgetID := uuid.MustParse(created["id"].(string))
	_, err := f.pool.Exec(t.Context(), `INSERT INTO widget_visitors(id,tenant_id,widget_id,credential_hash) VALUES ($1,'org-a',$2,'\x00')`, pageSessionVisitor, widgetID)
	require.NoError(t, err)
	thisPage, otherPage := uuid.New(), uuid.New()
	open := func(session any) uuid.UUID {
		id := uuid.New()
		_, insertErr := f.pool.Exec(t.Context(), `INSERT INTO conversations(id,tenant_id,agent_id,channel,widget_id,visitor_id,title,widget_session_id) VALUES ($1,'org-a',$2,'widget',$3,$4,'Chat',$5)`, id, f.agentA, widgetID, pageSessionVisitor, session)
		require.NoError(t, insertErr)
		_, insertErr = f.pool.Exec(t.Context(), `INSERT INTO messages(conversation_id,id,tenant_id,seq,role,parts) VALUES ($1,$2,'org-a',1,'assistant','[{"type":"text","text":"hi"}]')`, id, fmt.Sprint("m-", id))
		require.NoError(t, insertErr)
		return id
	}
	mine, earlier, legacy := open(thisPage), open(otherPage), open(nil)

	svc := widgetservice.NewVisitorService(widgetservice.VisitorServiceParams{DB: f.pool, Tx: postgres.NewTransactor(f.pool), Widgets: widgetrepository.NewWidgetRepo(), Visitors: widgetrepository.NewVisitorRepo(), Messages: convrepository.NewMessageRepo(), HistoryLimit: 2})
	controller := widgetcontroller.NewVisitorController(svc, pagination.Limits{Default: 10, Max: 100}, pagination.Limits{Default: 10, Max: 100}, pagination.Limits{Default: 10, Max: 10})
	claims := widgetmodel.VisitorClaims{TenantID: "org-a", WidgetID: widgetID, AgentID: f.agentA, VisitorID: pageSessionVisitor, SessionID: thisPage}
	reload := claims
	reload.SessionID = uuid.New()
	public := f.router.Group("/public/v1/widgets/:key", widgetmiddleware.VisitorAuth(historyAuthenticator{claims: map[string]widgetmodel.VisitorClaims{tokenThisPage: claims, tokenNextPage: reload}}))
	public.GET("/conversations", controller.HandlePublicConversations)
	public.GET("/conversations/:conversationId", controller.HandlePublicTranscript)
	public.GET("/conversations/:conversationId/messages", controller.HandlePublicMessages)
	as := func(token, path string) *httptest.ResponseRecorder {
		return send(f.router, http.MethodGet, path, "", map[string]string{"Authorization": "Bearer " + token})
	}

	listed := decodeData[[]map[string]any](t, as(tokenThisPage, pageSessionPath))
	require.Len(t, listed, 1, "the page sees only the conversation it opened")
	require.Equal(t, mine.String(), listed[0]["id"])
	require.Empty(t, decodeData[[]map[string]any](t, as(tokenNextPage, pageSessionPath)), "a reload starts with an empty list")

	for _, id := range []uuid.UUID{mine, earlier, legacy} {
		for _, suffix := range []string{"", "/messages"} {
			res := as(tokenNextPage, pageSessionPath+"/"+id.String()+suffix)
			require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
			require.Contains(t, res.Body.String(), "CONVERSATION_NOT_FOUND")
		}
	}
	for _, id := range []uuid.UUID{earlier, legacy} {
		require.Equal(t, http.StatusNotFound, as(tokenThisPage, pageSessionPath+"/"+id.String()).Code, "not even the same visitor's older sessions")
	}
	require.Equal(t, http.StatusOK, as(tokenThisPage, pageSessionPath+"/"+mine.String()).Code)
}
