package service

import (
	"context"
	stderrors "errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	auditActionConnectStarted = "composio.toolkit.connect_started"
	auditActionConnectFailed  = "composio.toolkit.connect_failed"
	auditActionDisconnected   = "composio.toolkit.disconnected"
	metaToolkit               = "toolkit"

	detailReasonKey = "reason"

	cacheKeySeparator = "\x1f"
	// toolkitFetchWorkers bounds the parallel catalog lookups that name the org's own toolkits.
	toolkitFetchWorkers = 8
)

// WithCatalog sets the catalog cache and the page Composio returns users to after authorizing. Without it the
// catalog is read from Composio on every call and the connect link carries no callback.
func WithCatalog(ttl time.Duration, entries int, callbackURL string) Option {
	return func(s *ComposioServiceImpl) {
		s.pages = newCatalogCache[pagination.Page[composiomodel.CatalogToolkit]](ttl, entries, time.Now)
		s.single = newCatalogCache[composiomodel.CatalogToolkit](ttl, entries, time.Now)
		s.callbackURL = callbackURL
	}
}

func (s *ComposioServiceImpl) catalogPage(ctx context.Context, q composiomodel.ToolkitQuery, params pagination.Params) (pagination.Page[composiomodel.CatalogToolkit], error) {
	load := func() (pagination.Page[composiomodel.CatalogToolkit], error) {
		return s.client.ListToolkits(ctx, s.apiKey, composioclient.CatalogQuery{Search: q.Search, Category: q.Category, Params: params})
	}
	if s.pages == nil {
		return load()
	}
	key := strings.Join([]string{strings.ToLower(q.Search), q.Category, params.Cursor, strconv.Itoa(params.Limit)}, cacheKeySeparator)
	return s.pages.get(key, load)
}

func (s *ComposioServiceImpl) catalogToolkit(ctx context.Context, slug string) (composiomodel.CatalogToolkit, error) {
	load := func() (composiomodel.CatalogToolkit, error) { return s.client.GetToolkit(ctx, s.apiKey, slug) }
	if s.single == nil {
		return load()
	}
	return s.single.get(slug, load)
}

// orgView is what the org already has: the enabled list and every account of its Composio user, grouped by toolkit.
type orgView struct {
	enabled  []string
	accounts map[string][]composiomodel.Account
}

func (s *ComposioServiceImpl) orgView(ctx context.Context) (orgView, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return orgView{}, err
	}
	view := orgView{accounts: map[string][]composiomodel.Account{}}
	connection, _, err := s.readConnection(ctx)
	switch {
	case stderrors.Is(err, errors.ErrComposioNotConfigured) && s.apiKey != "":
		// No toolkit was ever enabled: the list is empty, accounts may still exist.
	case err != nil:
		return orgView{}, err
	default:
		view.enabled = connection.Toolkits
	}
	accounts, err := s.client.ListAllAccounts(ctx, s.apiKey, composiomodel.UserID(tenantID))
	if err != nil {
		return orgView{}, err
	}
	for _, account := range accounts {
		view.accounts[account.Toolkit] = append(view.accounts[account.Toolkit], account)
	}
	return view, nil
}

func (v orgView) viewOf(toolkit composiomodel.CatalogToolkit) composiomodel.ToolkitView {
	status := composiomodel.StateOf(toolkit.AuthType, slices.Contains(v.enabled, toolkit.Slug), v.accounts[toolkit.Slug])
	return composiomodel.ToolkitView{CatalogToolkit: toolkit, State: status.State, AccountLabel: status.AccountLabel}
}

func (s *ComposioServiceImpl) Toolkits(ctx context.Context, q composiomodel.ToolkitQuery, params pagination.Params) (pagination.Page[composiomodel.ToolkitView], error) {
	if s.apiKey == "" {
		return pagination.Page[composiomodel.ToolkitView]{}, errors.ErrComposioNotConfigured
	}
	view, err := s.orgView(ctx)
	if err != nil {
		return pagination.Page[composiomodel.ToolkitView]{}, err
	}
	if q.Connected {
		return s.connectedToolkits(ctx, view, q, params)
	}
	page, err := s.catalogPage(ctx, q, params)
	if err != nil {
		return pagination.Page[composiomodel.ToolkitView]{}, err
	}
	items := make([]composiomodel.ToolkitView, 0, len(page.Items))
	for _, toolkit := range page.Items {
		items = append(items, view.viewOf(toolkit))
	}
	return pagination.Page[composiomodel.ToolkitView]{Items: items, NextCursor: page.NextCursor}, nil
}

// connectedToolkits lists every toolkit the org enabled or holds an account for. It is built from the org's own list
// and live accounts, not from catalog pages, so it remains complete even for enabled toolkits without an account.
func (s *ComposioServiceImpl) connectedToolkits(ctx context.Context, view orgView, q composiomodel.ToolkitQuery, params pagination.Params) (pagination.Page[composiomodel.ToolkitView], error) {
	slugs := slices.Clone(view.enabled)
	for slug := range view.accounts {
		if !slices.Contains(slugs, slug) {
			slugs = append(slugs, slug)
		}
	}
	toolkits := s.lookupToolkits(ctx, slugs)
	items := make([]composiomodel.ToolkitView, 0, len(toolkits))
	for _, toolkit := range toolkits {
		item := view.viewOf(toolkit)
		if matchesQuery(toolkit, q) {
			items = append(items, item)
		}
	}
	return pagination.FromSlice(items, params, func(item composiomodel.ToolkitView) pagination.Position {
		return pagination.Position{Key: strings.ToLower(item.Name), ID: item.Slug}
	})
}

// lookupToolkits names slugs from the catalog, a few at a time. A slug Composio no longer knows keeps its slug as name,
// so an old account stays visible and can still be disconnected.
func (s *ComposioServiceImpl) lookupToolkits(ctx context.Context, slugs []string) []composiomodel.CatalogToolkit {
	out := make([]composiomodel.CatalogToolkit, len(slugs))
	gate := make(chan struct{}, toolkitFetchWorkers)
	var wg sync.WaitGroup
	for i, slug := range slugs {
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			toolkit, err := s.catalogToolkit(ctx, slug)
			if err != nil {
				toolkit = composiomodel.CatalogToolkit{Slug: slug, Name: slug, AuthType: composiomodel.AuthOther}
			}
			out[i] = toolkit
		}()
	}
	wg.Wait()
	return out
}

func matchesQuery(toolkit composiomodel.CatalogToolkit, q composiomodel.ToolkitQuery) bool {
	if q.Category != "" && !slices.ContainsFunc(toolkit.Categories, func(c string) bool { return strings.EqualFold(c, q.Category) }) {
		return false
	}
	if q.Search == "" {
		return true
	}
	needle := strings.ToLower(q.Search)
	return strings.Contains(strings.ToLower(toolkit.Name), needle) || strings.Contains(strings.ToLower(toolkit.Slug), needle) ||
		strings.Contains(strings.ToLower(toolkit.Description), needle)
}

func (s *ComposioServiceImpl) Toolkit(ctx context.Context, slug string) (composiomodel.ToolkitStatus, error) {
	if s.apiKey == "" {
		return composiomodel.ToolkitStatus{}, errors.ErrComposioNotConfigured
	}
	slug, err := composiomodel.NormalizeToolkitSlug(slug)
	if err != nil {
		return composiomodel.ToolkitStatus{}, err
	}
	toolkit, err := s.catalogToolkit(ctx, slug)
	if err != nil {
		return composiomodel.ToolkitStatus{}, err
	}
	view, err := s.orgView(ctx)
	if err != nil {
		return composiomodel.ToolkitStatus{}, err
	}
	return composiomodel.StateOf(toolkit.AuthType, slices.Contains(view.enabled, slug), view.accounts[slug]), nil
}

// changeToolkits edits the enabled list under the connection's row lock and records one audit row. An unchanged list
// leaves the stored session alone: a new session is only needed when the toolkits differ.
func (s *ComposioServiceImpl) changeToolkits(ctx context.Context, action, slug string, edit func([]string) ([]string, error)) error {
	var err error
	for attempt := 1; ; attempt++ {
		err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
			connection, err := s.connectionForUpdate(ctx, tx)
			if err != nil {
				return err
			}
			next, err := edit(slices.Clone(connection.Toolkits))
			if err != nil {
				return err
			}
			if !slices.Equal(next, connection.Toolkits) {
				connection.Toolkits = next
				connection.SessionID, connection.MCPURL = "", ""
				connection.Status, connection.LastErrorCode = composiomodel.StatusUnknown, ""
				if err := s.connections.UpdateSettings(ctx, tx, connection); err != nil {
					return err
				}
			}
			return s.record(ctx, tx, action, connection, map[string]any{metaToolkit: slug})
		})
		if !postgres.IsUniqueViolation(err) || attempt >= insertAttempts {
			return err
		}
	}
}

func (s *ComposioServiceImpl) Connect(ctx context.Context, slug string) (composiomodel.ConnectLink, error) {
	if s.apiKey == "" {
		return composiomodel.ConnectLink{}, errors.ErrComposioNotConfigured
	}
	slug, err := composiomodel.NormalizeToolkitSlug(slug)
	if err != nil {
		return composiomodel.ConnectLink{}, err
	}
	toolkit, err := s.catalogToolkit(ctx, slug)
	if err != nil {
		return composiomodel.ConnectLink{}, err
	}
	added := false
	err = s.changeToolkits(ctx, auditActionConnectStarted, slug, func(list []string) ([]string, error) {
		if slices.Contains(list, slug) {
			return list, nil
		}
		if len(list) >= s.maxToolkits {
			return nil, errors.ErrComposioToolkitLimit
		}
		added = true
		return append(list, slug), nil
	})
	if err != nil {
		return composiomodel.ConnectLink{}, err
	}
	if toolkit.AuthType == composiomodel.AuthNone {
		return composiomodel.ConnectLink{State: composiomodel.ToolkitEnabled}, nil
	}
	link, err := s.openLink(ctx, slug)
	if err != nil {
		if added {
			s.withdraw(ctx, slug)
		}
		return composiomodel.ConnectLink{}, err
	}
	return composiomodel.ConnectLink{URL: link, ExpiresAt: s.now().Add(s.connectTTL)}, nil
}

// openLink asks Composio for the authorization link. The toolkit list just changed, so this opens a new session that
// includes the toolkit first; the link must sit on a connect host.
func (s *ComposioServiceImpl) openLink(ctx context.Context, slug string) (string, error) {
	session, key, err := s.ensure(ctx)
	if err != nil {
		return "", err
	}
	link, err := s.client.CreateLink(ctx, key, session.ID, slug, s.callbackURL)
	if err != nil {
		return "", err
	}
	if !allowedLink(link, s.connectHosts) {
		return "", errors.ErrComposioRejected.WithDetails(map[string]any{detailReasonKey: reasonConnectHost})
	}
	return link, nil
}

// withdraw takes back a toolkit a failed Connect had just added, so a toolkit that cannot be authorized does not stay in
// the list (and in every new session). The request may already be cancelled, so the write outlives it; a failure is only logged.
func (s *ComposioServiceImpl) withdraw(ctx context.Context, slug string) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statusWriteTimeout)
	defer cancel()
	err := s.changeToolkits(writeCtx, auditActionConnectFailed, slug, func(list []string) ([]string, error) {
		return slices.DeleteFunc(list, func(item string) bool { return item == slug }), nil
	})
	if err != nil && s.log != nil {
		s.log.WarnContext(ctx, "composio toolkit rollback failed", logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
}

func (s *ComposioServiceImpl) Disconnect(ctx context.Context, slug string) error {
	if s.apiKey == "" {
		return errors.ErrComposioNotConfigured
	}
	slug, err := composiomodel.NormalizeToolkitSlug(slug)
	if err != nil {
		return err
	}
	view, err := s.orgView(ctx)
	if err != nil {
		return err
	}
	// Every account of the toolkit goes (there can be several); one failure keeps the slug so the user can retry.
	if !slices.Contains(view.enabled, slug) && len(view.accounts[slug]) == 0 {
		return nil
	}
	for _, account := range view.accounts[slug] {
		if err := s.client.DeleteAccount(ctx, s.apiKey, account.ID); err != nil {
			return err
		}
	}
	err = s.changeToolkits(ctx, auditActionDisconnected, slug, func(list []string) ([]string, error) {
		return slices.DeleteFunc(list, func(item string) bool { return item == slug }), nil
	})
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return nil
	}
	return err
}
