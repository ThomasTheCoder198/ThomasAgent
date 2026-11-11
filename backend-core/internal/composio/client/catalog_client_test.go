package client_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
)

const toolkitsReply = `{"items":[
 {"slug":"gmail","name":"Gmail","auth_schemes":["OAUTH2"],"no_auth":false,
  "meta":{"logo":"https://logos.composio.dev/api/gmail","description":"Email","categories":[{"id":"email","name":"email"}]}},
 {"slug":"weather","name":"Weather","auth_schemes":[],"no_auth":true,"meta":{"logo":"","description":"","categories":[]}}],
 "next_cursor":"next-1"}`

func TestListToolkits_SendsSearchCategoryAndCursorAndMapsTheCatalog(t *testing.T) {
	stub := newStub(t, http.StatusOK, toolkitsReply)
	client, logs := newClient(t, stub)

	page, err := client.ListToolkits(t.Context(), testKey, composioclient.CatalogQuery{Search: "mail", Category: "email", Params: pagination.Params{Limit: 20, Cursor: "c0"}})
	require.NoError(t, err)

	got := stub.last.Load()
	require.Equal(t, http.MethodGet, got.method)
	require.Equal(t, "/api/v3.1/toolkits", got.path)
	require.Equal(t, "category=email&cursor=c0&limit=20&search=mail&sort_by=usage", got.rawQuery)
	require.Equal(t, testKey, got.header.Get("x-api-key"))
	require.Equal(t, "next-1", page.NextCursor)
	require.Len(t, page.Items, 2)
	require.Equal(t, composiomodel.CatalogToolkit{Slug: "gmail", Name: "Gmail", LogoURL: "https://logos.composio.dev/api/gmail",
		Description: "Email", Categories: []string{"email"}, AuthType: composiomodel.AuthOAuth}, page.Items[0])
	require.Equal(t, composiomodel.AuthNone, page.Items[1].AuthType)
	require.NotContains(t, logs.String(), testKey)
	require.Contains(t, logs.String(), "list_toolkits")
}

func TestGetToolkit_UnknownSlugIsToolkitNotFound(t *testing.T) {
	stub := newStub(t, http.StatusNotFound, `{"error":{"message":"nope"}}`)
	client, _ := newClient(t, stub)
	_, err := client.GetToolkit(t.Context(), testKey, "nope")
	require.ErrorIs(t, err, errors.ErrComposioToolkitNotFound)
	require.Equal(t, "/api/v3.1/toolkits/nope", stub.last.Load().path)
}

func TestGetToolkit_UsesManagedAuthSchemesWhenAuthSchemesAreOmitted(t *testing.T) {
	stub := newStub(t, http.StatusOK, `{"slug":"gmail","name":"Gmail","composio_managed_auth_schemes":["oauth2"],"meta":{"categories":[{"slug":"developer-tools","name":"Developer Tools"}]}}`)
	client, _ := newClient(t, stub)

	toolkit, err := client.GetToolkit(t.Context(), testKey, "gmail")
	require.NoError(t, err)
	require.Equal(t, composiomodel.AuthOAuth, toolkit.AuthType)
	require.Equal(t, []string{"developer-tools"}, toolkit.Categories)
}

func TestGetToolkit_UsesAuthConfigDetailsAndDoesNotAssumeMissingMetadataMeansNoAuth(t *testing.T) {
	client, _ := newClient(t, newStub(t, http.StatusOK, `{"slug":"hackernews","name":"Hacker News","auth_config_details":[{"mode":"NO_AUTH"}],"meta":{"categories":[]}}`))
	noAuth, err := client.GetToolkit(t.Context(), testKey, "hackernews")
	require.NoError(t, err)
	require.Equal(t, composiomodel.AuthNone, noAuth.AuthType)

	stub := newStub(t, http.StatusOK, `{"slug":"unknown","name":"Unknown","meta":{"categories":[]}}`)
	client, _ = newClient(t, stub)
	unknown, err := client.GetToolkit(t.Context(), testKey, "unknown")
	require.NoError(t, err)
	require.Equal(t, composiomodel.AuthOther, unknown.AuthType)
}

func TestCreateLink_PostsToolkitAndCallbackAndNeverLogsTheLink(t *testing.T) {
	stub := newStub(t, http.StatusCreated, `{"link_token":"lt","redirect_url":"https://connect.composio.dev/link/secret","connected_account_id":"ca_x"}`)
	client, logs := newClient(t, stub)

	link, err := client.CreateLink(t.Context(), testKey, "trs_abc", "gmail", "https://app.example.test/tools/composio/connected")
	require.NoError(t, err)
	require.Equal(t, "https://connect.composio.dev/link/secret", link)
	got := stub.last.Load()
	require.Equal(t, http.MethodPost, got.method)
	require.Equal(t, "/api/v3.1/tool_router/session/trs_abc/link", got.path)
	require.JSONEq(t, `{"toolkit":"gmail","callback_url":"https://app.example.test/tools/composio/connected"}`, string(got.body))
	require.NotContains(t, logs.String(), "secret")
	require.NotContains(t, logs.String(), "ca_x")
}

func TestCreateLink_ReplyWithoutALinkIsRejected(t *testing.T) {
	stub := newStub(t, http.StatusCreated, `{"link_token":"lt"}`)
	client, _ := newClient(t, stub)
	_, err := client.CreateLink(t.Context(), testKey, "trs_abc", "gmail", "")
	require.ErrorIs(t, err, errors.ErrComposioRejected)
}

func TestDeleteAccount_NotFoundCountsAsRemoved(t *testing.T) {
	stub := newStub(t, http.StatusNotFound, `{}`)
	client, _ := newClient(t, stub)
	require.NoError(t, client.DeleteAccount(t.Context(), testKey, "ca_gone"))
	got := stub.last.Load()
	require.Equal(t, http.MethodDelete, got.method)
	require.Equal(t, "/api/v3.1/connected_accounts/ca_gone", got.path)

	stub.status = http.StatusInternalServerError
	require.ErrorIs(t, client.DeleteAccount(t.Context(), testKey, "ca_x"), errors.ErrComposioUnavailable)
}

func TestListAllAccounts_KeepsIDAndLabelButNotTokens(t *testing.T) {
	stub := newStub(t, http.StatusOK, `{"items":[{"id":"ca_1","status":"ACTIVE","alias":null,"toolkit":{"slug":"github"},
		"data":{"displayName":"octo","access_token":"tok_secret"},"created_at":"2026-11-03T09:16:15.697Z"}],"next_cursor":null}`)
	client, _ := newClient(t, stub)
	accounts, err := client.ListAllAccounts(t.Context(), testKey, testUser)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Equal(t, "ca_1", accounts[0].ID)
	require.Equal(t, "github", accounts[0].Toolkit)
	require.Equal(t, "octo", accounts[0].Label)
	require.Contains(t, stub.last.Load().rawQuery, "user_ids="+testUser)
}
