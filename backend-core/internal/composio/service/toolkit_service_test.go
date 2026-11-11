package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	connectHost  = "connect.composio.dev"
	callbackURL  = "https://app.example.test/tools/composio/connected"
	secretLink   = "https://connect.composio.dev/link/secret-token"
	pageLimit    = 20
	maxToolkits  = 3
	slugGmail    = "gmail"
	slugGithub   = "github"
	slugWeather  = "weathermap"
	slugNotion   = "notion"
	slugSlack    = "slack"
	accountOne   = "ca_one"
	accountTwo   = "ca_two"
	accountOther = "ca_other"
)

func catalogWorld() *world {
	w := newWorld()
	w.catalog = []composiomodel.CatalogToolkit{
		{Slug: slugGmail, Name: "Gmail", AuthType: composiomodel.AuthOAuth, Categories: []string{"email"}},
		{Slug: slugGithub, Name: "GitHub", AuthType: composiomodel.AuthOAuth, Categories: []string{"developer tools"}},
		{Slug: slugWeather, Name: "Weather Map", AuthType: composiomodel.AuthNone},
		{Slug: slugNotion, Name: "Notion", AuthType: composiomodel.AuthOAuth},
		{Slug: slugSlack, Name: "Slack", AuthType: composiomodel.AuthOAuth, Categories: []string{"developer-tools"}},
	}
	w.linkURL = secretLink
	return w
}

func catalogService(w *world) composioservice.ComposioService {
	return composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, keyOne, fakeClient{w}, fakeTx{}, fakeAudit{w}, maxToolkits, nil,
		composioservice.WithConnectLinks([]string{connectHost}, 10*time.Minute),
		composioservice.WithCatalog(time.Minute, 10, callbackURL))
}

func userOf(tenantID string) string { return composiomodel.UserID(tenantID) }

func TestConnect_EnablesToolkitOpensSessionAndReturnsOnlyTheLink(t *testing.T) {
	w := catalogWorld()
	link, err := catalogService(w).Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	require.Equal(t, secretLink, link.URL)
	require.WithinDuration(t, time.Now().Add(10*time.Minute), link.ExpiresAt, time.Minute)
	require.Equal(t, []string{slugGmail}, w.connections[tenantA].Toolkits)
	require.Len(t, w.linkCalls, 1)
	require.Equal(t, linkCall{sessionID: "session-1", toolkit: slugGmail, callback: callbackURL}, w.linkCalls[0])
	require.Equal(t, []string{slugGmail}, w.created[0].toolkits, "the session is opened with the toolkit before the link is asked for")
	require.Len(t, w.audit, 1)
	require.Equal(t, "composio.toolkit.connect_started", w.audit[0].Action)
	require.Equal(t, map[string]any{"toolkit": slugGmail}, w.audit[0].Metadata)
}

func TestConnect_NoAuthToolkitIsEnabledWithoutALink(t *testing.T) {
	w := catalogWorld()
	link, err := catalogService(w).Connect(ctxOf(tenantA), slugWeather)
	require.NoError(t, err)
	require.Empty(t, link.URL)
	require.Equal(t, composiomodel.ToolkitEnabled, link.State)
	require.Equal(t, []string{slugWeather}, w.connections[tenantA].Toolkits)
	require.Empty(t, w.linkCalls)
}

func TestConnect_FullListIsRefusedAndNothingChanges(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	for _, slug := range []string{slugGmail, slugGithub, slugNotion} {
		_, err := svc.Connect(ctxOf(tenantA), slug)
		require.NoError(t, err)
	}
	_, err := svc.Connect(ctxOf(tenantA), slugSlack)
	require.ErrorIs(t, err, errors.ErrComposioToolkitLimit)
	require.Len(t, w.connections[tenantA].Toolkits, maxToolkits)
	_, err = svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err, "a toolkit that is already enabled can be connected again when the list is full")
}

func TestConnect_LinkOutsideConnectHostsIsRefusedWithoutTheURL(t *testing.T) {
	w := catalogWorld()
	w.linkURL = "https://evil.example.test/steal"
	_, err := catalogService(w).Connect(ctxOf(tenantA), slugGmail)
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.NotContains(t, err.Error(), "evil.example.test")
	for _, event := range w.audit {
		require.NotContains(t, event.Metadata, "url")
	}
}

func TestConnect_FailedLinkTakesBackTheToolkitItAdded(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGithub)
	require.NoError(t, err)
	w.linkURL = "https://evil.example.test/steal"
	_, err = svc.Connect(ctxOf(tenantA), slugGmail)
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.Equal(t, []string{slugGithub}, w.connections[tenantA].Toolkits, "gmail was added by the failed Connect and is taken back")

	_, err = svc.Connect(ctxOf(tenantA), slugGithub)
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.Equal(t, []string{slugGithub}, w.connections[tenantA].Toolkits, "a toolkit enabled before stays")
}

func TestConnect_UnknownToolkitChangesNothing(t *testing.T) {
	w := catalogWorld()
	_, err := catalogService(w).Connect(ctxOf(tenantA), "does_not_exist")
	require.ErrorIs(t, err, errors.ErrComposioToolkitNotFound)
	_, err = catalogService(w).Connect(ctxOf(tenantA), "Bad Slug!")
	require.ErrorIs(t, err, errors.ErrComposioToolkitNotFound)
	require.Empty(t, w.connections)
}

func TestDisconnect_DeletesEveryAccountOfThatToolkitOnlyThenRemovesTheSlug(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	_, err = svc.Connect(ctxOf(tenantA), slugGithub)
	require.NoError(t, err)
	w.accounts[userOf(tenantA)] = []composiomodel.Account{
		{ID: accountOne, Toolkit: slugGmail, Status: composiomodel.AccountActive},
		{ID: accountTwo, Toolkit: slugGmail, Status: "EXPIRED"},
		{ID: accountOther, Toolkit: slugGithub, Status: composiomodel.AccountActive},
	}
	w.audit = nil

	require.NoError(t, svc.Disconnect(ctxOf(tenantA), slugGmail))
	require.ElementsMatch(t, []string{accountOne, accountTwo}, w.deleted)
	require.Equal(t, []string{slugGithub}, w.connections[tenantA].Toolkits)
	require.Len(t, w.audit, 1)
	require.Equal(t, "composio.toolkit.disconnected", w.audit[0].Action)
	require.Equal(t, map[string]any{"toolkit": slugGmail}, w.audit[0].Metadata)
}

func TestDisconnect_FailedDeleteKeepsTheSlugAndReturnsTheError(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	w.accounts[userOf(tenantA)] = []composiomodel.Account{{ID: accountOne, Toolkit: slugGmail, Status: composiomodel.AccountActive}}
	w.deleteErr = map[string]error{accountOne: errors.ErrComposioUnavailable}

	err = svc.Disconnect(ctxOf(tenantA), slugGmail)
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Equal(t, []string{slugGmail}, w.connections[tenantA].Toolkits)
}

func TestDisconnect_NothingToDisconnectSucceedsWithoutCreatingAConnection(t *testing.T) {
	w := catalogWorld()
	require.NoError(t, catalogService(w).Disconnect(ctxOf(tenantA), slugGmail))
	require.Empty(t, w.connections)
}

func TestToolkits_StateComesFromTheOrgsListAndLiveAccounts(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	_, err = svc.Connect(ctxOf(tenantA), slugWeather)
	require.NoError(t, err)
	w.accounts[userOf(tenantA)] = []composiomodel.Account{
		{ID: accountOne, Toolkit: slugGmail, Status: composiomodel.AccountActive, Label: "me@example.test"},
		{ID: accountTwo, Toolkit: slugGithub, Status: "EXPIRED"},
	}

	page, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	states := map[string]composiomodel.ToolkitView{}
	for _, item := range page.Items {
		states[item.Slug] = item
	}
	require.Equal(t, composiomodel.ToolkitConnected, states[slugGmail].State)
	require.Equal(t, "me@example.test", states[slugGmail].AccountLabel)
	require.Equal(t, composiomodel.ToolkitNeedsReauth, states[slugGithub].State)
	require.Equal(t, composiomodel.ToolkitEnabled, states[slugWeather].State)
	require.Equal(t, composiomodel.ToolkitAvailable, states[slugNotion].State)

	other, err := svc.Toolkits(ctxOf(tenantB), composiomodel.ToolkitQuery{}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	for _, item := range other.Items {
		require.Equal(t, composiomodel.ToolkitAvailable, item.State, "another org sees none of this org's state")
	}
}

func TestToolkits_CatalogIsCachedAcrossOrgsButStateIsNot(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	query := composiomodel.ToolkitQuery{Search: "mail"}
	for _, tenantID := range []string{tenantA, tenantB, tenantA} {
		_, err := svc.Toolkits(ctxOf(tenantID), query, pagination.Params{Limit: pageLimit})
		require.NoError(t, err)
	}
	require.Equal(t, 1, w.catalogHits)
	_, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{Search: "other"}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	require.Equal(t, 2, w.catalogHits)
}

func TestToolkits_ConnectedFilterIsBuiltFromTheOrgNotTheCatalogPage(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err, "an enabled OAuth toolkit without an account remains findable")
	_, err = svc.Connect(ctxOf(tenantA), slugWeather)
	require.NoError(t, err)
	w.accounts[userOf(tenantA)] = []composiomodel.Account{{ID: accountTwo, Toolkit: slugSlack, Status: composiomodel.AccountActive}}
	w.catalogHits = 0

	page, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{Connected: true}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	var slugs []string
	for _, item := range page.Items {
		slugs = append(slugs, item.Slug)
	}
	require.Equal(t, []string{slugGmail, slugSlack, slugWeather}, slugs, "enabled toolkits and live accounts are complete")
	require.Equal(t, composiomodel.ToolkitAvailable, page.Items[0].State, "enabled without an account remains connectable")

	found, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{Connected: true, Search: "weath"}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	require.Len(t, found.Items, 1)

	categorized, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{Connected: true, Category: "developer-tools"}, pagination.Params{Limit: pageLimit})
	require.NoError(t, err)
	require.Len(t, categorized.Items, 1)
	require.Equal(t, []string{slugSlack}, []string{categorized.Items[0].Slug})
}

func TestToolkit_LiveStatusForThePoll(t *testing.T) {
	w := catalogWorld()
	svc := catalogService(w)
	_, err := svc.Connect(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	status, err := svc.Toolkit(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	require.Equal(t, composiomodel.ToolkitAvailable, status.State)

	w.accounts[userOf(tenantA)] = []composiomodel.Account{{ID: accountOne, Toolkit: slugGmail, Status: composiomodel.AccountActive, Label: "me"}}
	status, err = svc.Toolkit(ctxOf(tenantA), slugGmail)
	require.NoError(t, err)
	require.Equal(t, composiomodel.ToolkitStatus{State: composiomodel.ToolkitConnected, AccountLabel: "me"}, status)
}

func TestToolkits_NoPlatformKey(t *testing.T) {
	w := catalogWorld()
	svc := composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, "", fakeClient{w}, fakeTx{}, fakeAudit{w}, maxToolkits, nil)
	_, err := svc.Toolkits(ctxOf(tenantA), composiomodel.ToolkitQuery{}, pagination.Params{Limit: pageLimit})
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)
	_, err = svc.Connect(ctxOf(tenantA), slugGmail)
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)
}
