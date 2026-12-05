package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

// historyPageSession is the page session the history fixtures were created in.
var historyPageSession = uuid.MustParse("11111111-2222-4333-8444-555555555555")

type historyAuthenticator struct {
	claims map[string]widgetmodel.VisitorClaims
}

func (auth historyAuthenticator) Authenticate(_ context.Context, key, token string) (widgetmodel.VisitorClaims, error) {
	claims, ok := auth.claims[token]
	if !ok || key != "test" {
		return claims, errors.ErrVisitorTokenInvalid
	}
	return claims, nil
}

func TestWidgetHistoryHTTP_PublicAndOperatorPagesStayOwned(t *testing.T) {
	f := newWidgetAPIFixture(t)
	widgetPath := widgetPathFor("org-a", f.agentA, "")
	created := decodeData[map[string]any](t, send(f.router, http.MethodPut, widgetPath, widgetBody(""), nil))
	widgetID := uuid.MustParse(created["id"].(string))
	const firstVisitor = "vis_0123456789abcdefghijkl"
	const secondVisitor = "vis_abcdefghijkl0123456789"
	for _, visitor := range []string{firstVisitor, secondVisitor} {
		_, err := f.pool.Exec(t.Context(), `INSERT INTO widget_visitors(id,tenant_id,widget_id,credential_hash) VALUES ($1,'org-a',$2,'\x00')`, visitor, widgetID)
		require.NoError(t, err)
	}
	var conversation uuid.UUID
	for index := 0; index < 5; index++ {
		conversation = uuid.New()
		_, err := f.pool.Exec(t.Context(), `INSERT INTO conversations(id,tenant_id,agent_id,channel,widget_id,visitor_id,title,widget_session_id) VALUES ($1,'org-a',$2,'widget',$3,$4,'History',$5)`, conversation, f.agentA, widgetID, firstVisitor, historyPageSession)
		require.NoError(t, err)
		for seq := 1; seq <= 5; seq++ {
			_, err = f.pool.Exec(t.Context(), `INSERT INTO messages(conversation_id,id,tenant_id,seq,role,parts,metadata) VALUES ($1,$2,'org-a',$3,'assistant','[{"type":"text","text":"Visible"},{"type":"reasoning","text":"private reasoning"},{"type":"data-usage","data":{"private":true}},{"type":"dynamic-tool","toolCallId":"call","toolName":"Search","state":"output-available","input":{"private":true},"output":{"private":true}},{"type":"source-document","sourceId":"1","providerMetadata":{"thomas":{"n":1,"title":"Guide","fileName":"g.txt","section":"Intro","pageStart":1,"pageEnd":2,"snippet":"Visible excerpt","fileId":"private-file","blockIds":["private-block"]}}}]','{"private":"metadata"}')`, conversation, fmt.Sprintf("message-%d", seq), seq)
			require.NoError(t, err)
		}
	}
	svc := widgetservice.NewVisitorService(widgetservice.VisitorServiceParams{DB: f.pool, Tx: postgres.NewTransactor(f.pool), Widgets: widgetrepository.NewWidgetRepo(), Visitors: widgetrepository.NewVisitorRepo(), Messages: convrepository.NewMessageRepo(), HistoryLimit: 2})
	controller := widgetcontroller.NewVisitorController(svc, pagination.Limits{Default: 2, Max: 100}, pagination.Limits{Default: 2, Max: 100}, pagination.Limits{Default: 2, Max: 2})
	claims := widgetmodel.VisitorClaims{TenantID: "org-a", WidgetID: widgetID, AgentID: f.agentA, VisitorID: firstVisitor, SessionID: historyPageSession}
	second := claims
	second.VisitorID = secondVisitor
	// Same visitor and widget, another page load: the earlier page's conversations are gone for it (RBAC D10).
	nextPage := claims
	nextPage.SessionID = uuid.New()
	otherOrg := claims
	otherOrg.TenantID = "org-b"
	otherOrg.AgentID = f.agentB
	public := f.router.Group("/public/v1/widgets/:key", widgetmiddleware.VisitorAuth(historyAuthenticator{claims: map[string]widgetmodel.VisitorClaims{"first": claims, "second": second, "other-org": otherOrg, "next-page": nextPage}}))
	public.GET("/conversations", controller.HandlePublicConversations)
	public.GET("/conversations/:conversationId", controller.HandlePublicTranscript)
	public.GET("/conversations/:conversationId/messages", controller.HandlePublicMessages)
	get := func(path string) *httptest.ResponseRecorder {
		return send(f.router, http.MethodGet, path, "", map[string]string{"Authorization": "Bearer first"})
	}
	const publicPath = "/public/v1/widgets/test/conversations"
	require.Len(t, walkCollection(t, get, publicPath), 5)
	require.Len(t, decodeData[[]map[string]any](t, get(publicPath)), 2)
	require.Equal(t, http.StatusBadRequest, get(publicPath+"?limit=3").Code)
	path := publicPath + "/" + conversation.String() + "/messages"
	rows := walkCollection(t, get, path)
	require.Len(t, rows, 5)
	for index, row := range rows {
		require.Equal(t, fmt.Sprintf("message-%d", 5-index), row["id"])
		require.NotContains(t, fmt.Sprint(row), "private")
		require.Contains(t, fmt.Sprint(row), "Visible excerpt")
		require.Contains(t, fmt.Sprint(row), "output-available")
	}
	preview := decodeData[map[string]any](t, get(publicPath+"/"+conversation.String()))
	require.Len(t, preview["messages"], 2)
	require.NotContains(t, fmt.Sprint(preview), "private")
	require.Equal(t, http.StatusUnauthorized, send(f.router, http.MethodGet, publicPath, "", nil).Code)
	for _, collection := range []string{publicPath, path} {
		require.Equal(t, http.StatusBadRequest, get(collection+"?cursor=!!!").Code)
		require.Equal(t, http.StatusBadRequest, get(collection+"?limit=0").Code)
	}
	nextGet := func(path string) *httptest.ResponseRecorder {
		return send(f.router, http.MethodGet, path, "", map[string]string{"Authorization": "Bearer next-page"})
	}
	require.Empty(t, decodeData[[]map[string]any](t, nextGet(publicPath)), "TestWidgetPublic_ConversationsOnlyFromThisPageSession: the list is empty")
	for _, suffix := range []string{"", "/messages"} {
		res := nextGet(publicPath + "/" + conversation.String() + suffix)
		require.Equal(t, http.StatusNotFound, res.Code)
		require.Contains(t, res.Body.String(), "CONVERSATION_NOT_FOUND")
	}
	for _, token := range []string{"second", "other-org"} {
		for _, suffix := range []string{"", "/messages"} {
			require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, publicPath+"/"+conversation.String()+suffix, "", map[string]string{"Authorization": "Bearer " + token}).Code)
		}
	}
	operator := widgetPath + "/visitors/" + firstVisitor + "/conversations/" + conversation.String() + "/messages"
	operatorGet := func(path string) *httptest.ResponseRecorder { return send(f.router, http.MethodGet, path, "", nil) }
	operatorRows := walkCollection(t, operatorGet, operator)
	require.Len(t, operatorRows, 5)
	require.Contains(t, fmt.Sprint(operatorRows), "private reasoning")
	require.Equal(t, http.StatusBadRequest, operatorGet(operator+"?cursor=!!!").Code)
	require.Equal(t, http.StatusBadRequest, operatorGet(operator+"?limit=0").Code)
	wrong := widgetPathFor("org-b", f.agentA, "") + "/visitors/" + firstVisitor + "/conversations/" + conversation.String() + "/messages"
	require.Equal(t, http.StatusNotFound, operatorGet(wrong).Code)
}
