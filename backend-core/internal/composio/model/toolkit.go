package model

import (
	"slices"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// ToolkitState is where one toolkit stands for the org, as the catalog shows it.
type ToolkitState string

const (
	// ToolkitAvailable: not enabled, no account.
	ToolkitAvailable ToolkitState = "available"
	// ToolkitConnected: an ACTIVE account of the org's Composio user exists and the toolkit is enabled.
	ToolkitConnected ToolkitState = "connected"
	// ToolkitEnabled: a toolkit that needs no account (AuthNone) is on for the org.
	ToolkitEnabled ToolkitState = "enabled"
	// ToolkitNeedsReauth: an account exists but is not ACTIVE (expired, failed, inactive).
	ToolkitNeedsReauth ToolkitState = "needs_reauth"
)

// AuthType is how a toolkit authenticates, reduced from Composio's scheme names to what the UI says.
type AuthType string

const (
	AuthOAuth  AuthType = "oauth"
	AuthAPIKey AuthType = "api_key"
	AuthNone   AuthType = "none"
	AuthOther  AuthType = "other"
)

// AccountActive is the status Composio gives a usable account; every other status needs a new authorization.
const AccountActive = "ACTIVE"

// Statuses of an account whose authorization has begun and not ended: not usable yet, but not a failure either, so the
// toolkit does not read "needs re-auth" while the user is still in the sign-in window.
var accountPending = []string{"INITIATED", "INITIALIZING"}

// Composio's own scheme names; they are an external vocabulary, so they are matched case-insensitively.
var (
	oauthSchemes  = []string{"OAUTH2", "OAUTH1", "OAUTH"}
	apiKeySchemes = []string{"API_KEY", "BEARER_TOKEN", "BASIC", "BASIC_WITH_JWT"}
)

const noAuthScheme = "NO_AUTH"

// CatalogToolkit is one entry of Composio's toolkit catalog. The slug is an opaque id for the UI and the routes.
type CatalogToolkit struct {
	Slug        string
	Name        string
	LogoURL     string
	Description string
	Categories  []string
	AuthType    AuthType
}

// ToolkitView is a catalog entry with the org's state of it.
type ToolkitView struct {
	CatalogToolkit
	State ToolkitState
	// AccountLabel names the connected account when Composio gives one; never an id.
	AccountLabel string
}

// ToolkitStatus is the live state of one toolkit for the org (the poll target after Connect).
type ToolkitStatus struct {
	State        ToolkitState
	AccountLabel string
}

// ToolkitQuery narrows the catalog: Search matches the name or description in any part, Category a Composio category.
// Connected lists only toolkits the org can use: an active account, one that needs re-auth, or an enabled no-auth toolkit.
type ToolkitQuery struct {
	Search    string
	Category  string
	Connected bool
}

// ConnectLink is what Connect returns: the one URL the user opens, or none for a toolkit that needs no account.
type ConnectLink struct {
	URL       string
	ExpiresAt time.Time
	// State is ToolkitEnabled when the toolkit needed no account and is already on.
	State ToolkitState
}

// AuthTypeOf reduces Composio's auth scheme names. A toolkit that lists no scheme at all needs no account (Composio
// leaves auth_schemes empty for those, and refuses a link for them with "does not require authentication").
func AuthTypeOf(schemes []string) AuthType {
	if len(schemes) == 0 {
		return AuthNone
	}
	upper := make([]string, 0, len(schemes))
	for _, scheme := range schemes {
		upper = append(upper, strings.ToUpper(scheme))
	}
	has := func(names []string) bool {
		return slices.ContainsFunc(upper, func(s string) bool { return slices.Contains(names, s) })
	}
	switch {
	case has(oauthSchemes):
		return AuthOAuth
	case has(apiKeySchemes):
		return AuthAPIKey
	case slices.Contains(upper, noAuthScheme):
		return AuthNone
	default:
		return AuthOther
	}
}

// StateOf decides a toolkit's state from the org's enabled list and its accounts (all of one toolkit).
func StateOf(auth AuthType, enabled bool, accounts []Account) ToolkitStatus {
	hasActive, label, settled := summarizeAccounts(accounts)
	switch {
	case hasActive && enabled:
		return ToolkitStatus{State: ToolkitConnected, AccountLabel: label}
	case settled > 0 && !hasActive:
		return ToolkitStatus{State: ToolkitNeedsReauth}
	case hasActive:
		// An account without the toolkit on (the list was edited by hand): still connected, the next Connect enables it.
		return ToolkitStatus{State: ToolkitConnected, AccountLabel: label}
	case enabled && auth == AuthNone:
		return ToolkitStatus{State: ToolkitEnabled}
	default:
		return ToolkitStatus{State: ToolkitAvailable}
	}
}

// statusFailed is Composio's status for a sign-in that errored; it never held usable credentials.
const statusFailed = "FAILED"

// Abandoned reports a sign-in that never completed: it failed, ended without credentials, or is still INITIATED after
// the link's TTL. Such an account counts as no account. An ACTIVE account, and one whose credentials lapsed (EXPIRED,
// INACTIVE), is never abandoned: only the user's own accounts are left alone.
func (a Account) Abandoned(now time.Time, ttl time.Duration) bool {
	switch {
	case a.Status == AccountActive:
		return false
	case a.NeverAuthorized, strings.EqualFold(a.Status, statusFailed):
		return true
	default:
		return IsPending(a) && a.CreatedAt.Before(now.Add(-ttl))
	}
}

// IsPending reports an account whose sign-in has begun and not ended.
func IsPending(account Account) bool {
	return slices.Contains(accountPending, strings.ToUpper(account.Status))
}

// summarizeAccounts reports whether an ACTIVE account exists, its label, and how many accounts are settled: not being
// authorized and not a sign-in that never completed.
func summarizeAccounts(accounts []Account) (hasActive bool, label string, settled int) {
	for _, account := range accounts {
		if slices.Contains(accountPending, strings.ToUpper(account.Status)) || account.NeverAuthorized || strings.EqualFold(account.Status, statusFailed) {
			continue
		}
		settled++
		if account.Status == AccountActive {
			hasActive = true
			if label == "" {
				label = account.Label
			}
		}
	}
	return hasActive, label, settled
}

// NormalizeToolkitSlug validates one slug taken from a route.
func NormalizeToolkitSlug(slug string) (string, error) {
	if !toolkitPattern.MatchString(slug) {
		return "", errors.ErrComposioToolkitNotFound
	}
	return slug, nil
}
