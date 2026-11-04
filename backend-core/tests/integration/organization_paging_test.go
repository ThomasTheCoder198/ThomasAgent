package integration

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

type orgPage struct {
	Data []map[string]any `json:"data"`
	Meta struct {
		Page httpx.PageInfo `json:"page"`
	} `json:"meta"`
}

func getOrgPage(t *testing.T, router http.Handler, query url.Values) (int, orgPage) {
	t.Helper()
	res := send(router, http.MethodGet, "/api/v1/orgs?"+query.Encode(), "", nil)
	var page orgPage
	if res.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page), res.Body.String())
	}
	return res.Code, page
}

func TestOrganizationHTTP_ListPagesByNameWithoutSkippingOrRepeating(t *testing.T) {
	router, _, _ := newOrganizationRouter(t, newFakeRagx(t))
	// Mixed case, a pipe (the cursor separator) and a name that is a prefix of another: the order is lower(name), id.
	names := []string{"delta", "Alpha", "charlie|x", "Bravo", "echo", "alpha2", "foxtrot"}
	for _, name := range names {
		status, _ := createOrg(t, router, name)
		require.Equal(t, http.StatusCreated, status)
	}

	var seen []string
	cursor := ""
	for pages := 0; ; pages++ {
		require.Less(t, pages, len(names), "the cursor must reach the end")
		query := url.Values{"limit": {"3"}}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		status, page := getOrgPage(t, router, query)
		require.Equal(t, http.StatusOK, status)
		require.LessOrEqual(t, len(page.Data), 3)
		require.Equal(t, 3, page.Meta.Page.Limit)
		for _, org := range page.Data {
			seen = append(seen, org["name"].(string))
		}
		if page.Meta.Page.Cursor == nil {
			break
		}
		cursor = *page.Meta.Page.Cursor
	}
	require.Equal(t, []string{"Alpha", "alpha2", "Bravo", "charlie|x", "delta", "echo", "foxtrot"}, seen)
}

func TestOrganizationHTTP_ListFiltersByNameAndRejectsBadPaging(t *testing.T) {
	router, _, _ := newOrganizationRouter(t, newFakeRagx(t))
	for _, name := range []string{"Acme Retail", "acme labs", "Zeta 100%", `Zeta\files`, "Zetafiles"} {
		status, _ := createOrg(t, router, name)
		require.Equal(t, http.StatusCreated, status)
	}

	status, page := getOrgPage(t, router, url.Values{"q": {"ACME"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Data, 2)
	require.Nil(t, page.Meta.Page.Cursor)

	_, page = getOrgPage(t, router, url.Values{"q": {"100%"}})
	require.Len(t, page.Data, 1, "a percent sign in q is literal")
	_, page = getOrgPage(t, router, url.Values{"q": {"%"}})
	require.Len(t, page.Data, 1, "and is not a wildcard")
	status, page = getOrgPage(t, router, url.Values{"q": {`\`}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Data, 1, "a backslash in q is literal")
	require.Equal(t, `Zeta\files`, page.Data[0]["name"])

	for name, query := range map[string]url.Values{
		"limit zero":     {"limit": {"0"}},
		"limit too big":  {"limit": {"201"}},
		"limit not int":  {"limit": {"x"}},
		"cursor garbage": {"cursor": {"!!"}},
		"cursor no id":   {"cursor": {strings.Repeat("A", 4)}},
	} {
		status, _ = getOrgPage(t, router, query)
		require.Equal(t, http.StatusBadRequest, status, name)
	}
}
