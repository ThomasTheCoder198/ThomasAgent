package controller

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/limiter"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	maxLoginBodyBytes = 4 << 10
	// logIdentity is the keyed hash of the email a failed login named.
	logIdentity = "identity"
)

type AuthControllerParams struct {
	AuthService        service.AuthService
	Limiter            *limiter.LoginLimiter
	CookieSecure       bool
	TrustedProxyHeader string
	TrustedProxyCIDRs  []netip.Prefix
	Logger             *slog.Logger
	// Memberships supplies /auth/me with the member's orgs; nil answers an empty list (tests).
	Memberships MembershipLister
	// PublicWebURL is where the Google callback sends the browser: "/" after a sign-in, "/login?error=…" otherwise.
	PublicWebURL string
	// GoogleStateTTL is the max-age of the nonce cookie, equal to the lifetime of the server-side state.
	GoogleStateTTL time.Duration
}

// MembershipLister is declared by its consumer; membership.MembershipDirectory satisfies it.
type MembershipLister interface {
	ListForUser(ctx context.Context, userID uuid.UUID) ([]membermodel.Member, error)
}

// AuthController serves login, logout and the current user.
type AuthController struct {
	authService  service.AuthService
	limiter      *limiter.LoginLimiter
	cookieSecure bool
	clientIPs    *httpx.ClientIPResolver
	log          *slog.Logger
	memberships  MembershipLister
	webURL       string
	stateTTL     time.Duration
}

func NewAuthController(params AuthControllerParams) *AuthController {
	return &AuthController{
		authService:  params.AuthService,
		limiter:      params.Limiter,
		cookieSecure: params.CookieSecure,
		clientIPs:    httpx.NewClientIPResolver(params.TrustedProxyHeader, params.TrustedProxyCIDRs),
		log:          params.Logger,
		memberships:  params.Memberships,
		webURL:       strings.TrimRight(params.PublicWebURL, "/"),
		stateTTL:     params.GoogleStateTTL,
	}
}

func (c *AuthController) HandleLogin(ctx *gin.Context) {
	ctx.Request = ctx.Request.WithContext(tenant.WithID(ctx.Request.Context(), tenant.PlatformID))
	res, req := ctx.Writer, ctx.Request
	res.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	ip := c.clientIP(req)
	var request dto.LoginRequest
	if err := httpx.DecodeJSON(res, req, &request, maxLoginBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	decision, err := c.limiter.Check(req.Context(), request.Email, ip)
	if err != nil {
		c.writeLimiterError(ctx, decision, err)
		return
	}
	user, issued, err := c.authService.Login(req.Context(), request.Email, request.Password)
	if err != nil {
		if errors.ToAppError(err).Code == errors.CodeAuthInvalidCredentials && c.log != nil {
			c.log.WarnContext(req.Context(), "auth login failed", slog.String(logging.FieldEvent, service.AuditActionLoginFail), slog.String(logIdentity, c.limiter.Identity(request.Email)))
		}
		httpx.Fail(ctx, err)
		return
	}
	if err := c.limiter.ResetLogin(req.Context(), request.Email, ip); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	util.SetSessionCookies(res, issued, c.cookieSecure)
	httpx.Success(ctx, http.StatusOK, dto.NewLoginResponse(user, issued))
}

func (c *AuthController) writeLimiterError(ctx *gin.Context, decision limiter.LoginLimitDecision, err error) {
	if decision.EmailTripped {
		if auditErr := c.authService.RecordFailedLogin(ctx.Request.Context()); auditErr != nil && c.log != nil {
			c.log.WarnContext(ctx.Request.Context(), "auth limiter audit unavailable")
		}
	}
	appErr := errors.ToAppError(err)
	if appErr.Code == errors.CodeRateLimited {
		if seconds, ok := appErr.Details[ratelimit.DetailRetryAfterSeconds].(int64); ok {
			ctx.Writer.Header().Set(httpx.HeaderRetryAfter, strconv.FormatInt(seconds, 10))
		}
	}
	httpx.Fail(ctx, err)
}

// HandleLogout runs behind RequireSession, so the session cookie is known to exist.
func (c *AuthController) HandleLogout(ctx *gin.Context) {
	cookie, _ := ctx.Request.Cookie(util.SessionCookie)
	if err := c.authService.Logout(ctx.Request.Context(), cookie.Value); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	util.ClearSessionCookies(ctx.Writer, c.cookieSecure)
	httpx.Success(ctx, http.StatusOK, dto.LogoutResponse{LoggedOut: true})
}

func (c *AuthController) HandleMe(ctx *gin.Context) {
	ctx.Writer.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	user, _ := middleware.UserFromContext(ctx.Request.Context())
	memberships, err := c.membershipsOf(ctx.Request.Context(), user)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, dto.MeResponse{User: dto.NewUserResponse(user), Kind: string(user.Kind), Memberships: memberships})
}

// membershipsOf lists the orgs of a member; the admin has none to list. The slice is never nil, so the JSON is [].
func (c *AuthController) membershipsOf(ctx context.Context, user model.User) ([]dto.MembershipResponse, error) {
	out := []dto.MembershipResponse{}
	if user.IsPlatformAdmin() || c.memberships == nil {
		return out, nil
	}
	rows, err := c.memberships.ListForUser(ctx, user.ID)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	for _, row := range rows {
		out = append(out, dto.MembershipResponse{OrgID: row.OrgID, Permissions: row.Permissions.Strings()})
	}
	return out, nil
}
