# Google HTTP clients

## Purpose
Bounded OAuth token/userinfo/revoke requests and Drive file metadata/export construction. `KindOf` maps a Drive MIME type to a KB source kind; a Drive 5xx, 429 or network failure is `DEPENDENCY_TIMEOUT`, 403/404 `GOOGLE_FILE_NOT_SUPPORTED`, 401 `GOOGLE_AUTH_REQUIRED`.

## Entry points
`NewOAuthClient` and `NewDriveClient`; see the parent module README for interfaces,
configuration and security boundaries.

## Dependencies
Injected `http.Client`; `golang.org/x/oauth2` performs PKCE and token exchange.
Production transport wiring supplies RED metrics. OAuth errors discard remote
response bodies and transport errors so credentials cannot enter error details.

## Tests
`go test ./internal/google/client -count=1`; all servers and credentials are synthetic.

## Member sign-in (RBAC B7)
With `OAuthClientConfig.Scopes` set to `GoogleSignInScopes` (`openid email profile`) the same client serves member sign-in: `SignInURL` builds the PKCE S256 URL without offline access, `Exchange` is unchanged, and `Identity` reads `sub`, `email`, `email_verified` (bool, or the legacy string `"true"`) and `name` from the OpenID userinfo. A reply without `sub` or `email` is `GOOGLE_OAUTH_FAILED`. `auth/client` adapts it for the auth domain.
