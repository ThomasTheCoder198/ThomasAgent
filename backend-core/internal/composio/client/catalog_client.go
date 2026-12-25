package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	toolkitsPath      = "/api/v3.1/toolkits"
	linkPathFormat    = "/api/v3.1/tool_router/session/%s/link"
	accountPathFormat = "/api/v3.1/connected_accounts/%s"
	querySearch       = "search"
	queryCategory     = "category"
	querySortBy       = "sort_by"
	sortByUsage       = "usage"
	opListToolkits    = "list_toolkits"
	opGetToolkit      = "get_toolkit"
	opCreateLink      = "create_link"
	opDeleteAccount   = "delete_account"
	opListAllAccounts = "list_all_accounts"
	reasonLinkMissing = "no_redirect_url"
	// maxAccountPages x accountPageSize bounds how many accounts one org listing reads.
	maxAccountPages = 20
	accountPageSize = 100
)

// CatalogQuery is one catalog page request; Params.Cursor is Composio's own.
type CatalogQuery struct {
	Search   string
	Category string
	Params   pagination.Params
}

type toolkitItem struct {
	Slug               string   `json:"slug"`
	Name               string   `json:"name"`
	AuthSchemes        []string `json:"auth_schemes"`
	ManagedAuthSchemes []string `json:"composio_managed_auth_schemes"`
	AuthConfigDetails  []struct {
		Mode string `json:"mode"`
	} `json:"auth_config_details"`
	NoAuth bool `json:"no_auth"`
	Meta   struct {
		Logo        string `json:"logo"`
		Description string `json:"description"`
		Categories  []struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"categories"`
	} `json:"meta"`
}

func (item toolkitItem) model() composiomodel.CatalogToolkit {
	auth := composiomodel.AuthOther
	schemes := item.AuthSchemes
	if len(schemes) == 0 {
		schemes = item.ManagedAuthSchemes
	}
	if len(schemes) == 0 && len(item.AuthConfigDetails) > 0 {
		schemes = make([]string, 0, len(item.AuthConfigDetails))
		for _, detail := range item.AuthConfigDetails {
			schemes = append(schemes, detail.Mode)
		}
	}
	if len(schemes) > 0 {
		auth = composiomodel.AuthTypeOf(schemes)
	}
	if item.NoAuth {
		auth = composiomodel.AuthNone
	}
	categories := make([]string, 0, len(item.Meta.Categories))
	for _, category := range item.Meta.Categories {
		id := category.ID
		if id == "" {
			id = category.Slug
		}
		if id == "" {
			id = category.Name
		}
		categories = append(categories, id)
	}
	return composiomodel.CatalogToolkit{Slug: item.Slug, Name: item.Name, LogoURL: item.Meta.Logo,
		Description: item.Meta.Description, Categories: categories, AuthType: auth}
}

// ListToolkits returns one page of Composio's toolkit catalog, most used first. The catalog is the same for every
// org, so callers may cache it; org state is not part of it.
func (c *RESTClient) ListToolkits(ctx context.Context, apiKey string, query CatalogQuery) (pagination.Page[composiomodel.CatalogToolkit], error) {
	start := time.Now()
	page, err := c.listToolkits(ctx, apiKey, query)
	c.logCall(ctx, opListToolkits, start, err)
	return page, err
}

func (c *RESTClient) listToolkits(ctx context.Context, apiKey string, query CatalogQuery) (pagination.Page[composiomodel.CatalogToolkit], error) {
	values := url.Values{queryLimit: {strconv.Itoa(query.Params.Limit)}, querySortBy: {sortByUsage}}
	if query.Params.Cursor != "" {
		values.Set(queryCursor, query.Params.Cursor)
	}
	if query.Search != "" {
		values.Set(querySearch, query.Search)
	}
	if query.Category != "" {
		values.Set(queryCategory, query.Category)
	}
	body, err := c.do(ctx, http.MethodGet, toolkitsPath, values.Encode(), apiKey, nil)
	if err != nil {
		return pagination.Page[composiomodel.CatalogToolkit]{}, err
	}
	var reply struct {
		Items      []toolkitItem `json:"items"`
		NextCursor string        `json:"next_cursor"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return pagination.Page[composiomodel.CatalogToolkit]{}, errors.ErrComposioUnavailable.WithDetails(map[string]any{composiomodel.DetailReason: reasonBadResponse})
	}
	items := make([]composiomodel.CatalogToolkit, 0, len(reply.Items))
	for _, item := range reply.Items {
		items = append(items, item.model())
	}
	return pagination.Page[composiomodel.CatalogToolkit]{Items: items, NextCursor: reply.NextCursor}, nil
}

// GetToolkit returns one catalog entry; an unknown slug is COMPOSIO_TOOLKIT_NOT_FOUND.
func (c *RESTClient) GetToolkit(ctx context.Context, apiKey, slug string) (composiomodel.CatalogToolkit, error) {
	start := time.Now()
	toolkit, err := c.getToolkit(ctx, apiKey, slug)
	c.logCall(ctx, opGetToolkit, start, err)
	return toolkit, err
}

func (c *RESTClient) getToolkit(ctx context.Context, apiKey, slug string) (composiomodel.CatalogToolkit, error) {
	body, err := c.doMapped(ctx, http.MethodGet, toolkitsPath+"/"+url.PathEscape(slug), "", apiKey, nil, notFoundIsToolkit)
	if err != nil {
		return composiomodel.CatalogToolkit{}, err
	}
	var item toolkitItem
	if err := json.Unmarshal(body, &item); err != nil || item.Slug == "" {
		return composiomodel.CatalogToolkit{}, errors.ErrComposioUnavailable.WithDetails(map[string]any{composiomodel.DetailReason: reasonBadResponse})
	}
	return item.model(), nil
}

// notFoundIsToolkit gives a 404 on a toolkit route its own code; every other status keeps the shared mapping.
func notFoundIsToolkit(status int) error {
	if status == http.StatusNotFound {
		return errors.ErrComposioToolkitNotFound
	}
	return statusError(status)
}

// ListAllAccounts reads every account of the org's Composio user (a handful, bounded by maxAccountPages) so the
// catalog can say which toolkits are connected without one call per toolkit.
func (c *RESTClient) ListAllAccounts(ctx context.Context, apiKey, userID string) ([]composiomodel.Account, error) {
	start := time.Now()
	accounts, err := c.listAllAccounts(ctx, apiKey, userID)
	c.logCall(ctx, opListAllAccounts, start, err)
	return accounts, err
}

func (c *RESTClient) listAllAccounts(ctx context.Context, apiKey, userID string) ([]composiomodel.Account, error) {
	var all []composiomodel.Account
	params := pagination.Params{Limit: accountPageSize}
	for range maxAccountPages {
		page, err := c.listAccounts(ctx, apiKey, userID, params)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.NextCursor == "" {
			return all, nil
		}
		params.Cursor = page.NextCursor
	}
	return all, nil
}

type linkBody struct {
	Toolkit     string `json:"toolkit"`
	CallbackURL string `json:"callback_url,omitempty"`
}

// CreateLink asks Composio for the authorization link of one toolkit under an open Tool Router session. The URL is a
// short-lived capability: it is returned to the caller and never logged.
func (c *RESTClient) CreateLink(ctx context.Context, apiKey, sessionID, toolkit, callbackURL string) (string, error) {
	start := time.Now()
	link, err := c.createLink(ctx, apiKey, sessionID, toolkit, callbackURL)
	c.logCall(ctx, opCreateLink, start, err)
	return link, err
}

func (c *RESTClient) createLink(ctx context.Context, apiKey, sessionID, toolkit, callbackURL string) (string, error) {
	payload, err := json.Marshal(linkBody{Toolkit: toolkit, CallbackURL: callbackURL})
	if err != nil {
		return "", fmt.Errorf("encode composio link request: %w", err)
	}
	body, err := c.do(ctx, http.MethodPost, fmt.Sprintf(linkPathFormat, url.PathEscape(sessionID)), "", apiKey, payload)
	if err != nil {
		return "", err
	}
	var reply struct {
		RedirectURL string `json:"redirect_url"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || reply.RedirectURL == "" {
		return "", errors.ErrComposioRejected.WithDetails(map[string]any{composiomodel.DetailReason: reasonLinkMissing})
	}
	return reply.RedirectURL, nil
}

// DeleteAccount removes one connected account. An account Composio no longer has counts as removed.
func (c *RESTClient) DeleteAccount(ctx context.Context, apiKey, accountID string) error {
	start := time.Now()
	_, err := c.doMapped(ctx, http.MethodDelete, fmt.Sprintf(accountPathFormat, url.PathEscape(accountID)), "", apiKey, nil, func(status int) error {
		if status == http.StatusNotFound {
			return nil
		}
		return statusError(status)
	})
	c.logCall(ctx, opDeleteAccount, start, err)
	return err
}
