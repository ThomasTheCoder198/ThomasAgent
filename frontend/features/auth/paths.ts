/** Core auth endpoints (contracts/openapi/core.v1.yaml) and the web routes around them. */
export const AUTH_PATHS = {
  login: "/api/v1/auth/login",
  me: "/api/v1/auth/me",
  logout: "/api/v1/auth/logout",
  /** Public: which sign-in methods the login page may offer. */
  providers: "/api/v1/auth/providers",
  /** Public browser navigations of member sign-in; core answers them with redirects. */
  googleStart: "/api/v1/auth/google/start",
  googleCallback: "/api/v1/auth/google/callback",
} as const;

const GOOGLE_AUTH_PREFIX = "/api/v1/auth/google/";

/**
 * Core routes that work without a session. The web proxy never session-checks `/api/*` (Next rewrites it to core, which
 * decides), so this list documents the contract and the proxy test pins that these paths are not redirected to login.
 */
export function isPublicAuthPath(pathname: string): boolean {
  return (
    pathname === AUTH_PATHS.login ||
    pathname === AUTH_PATHS.providers ||
    pathname.startsWith(GOOGLE_AUTH_PREFIX)
  );
}

export const SESSION_COOKIE = "thomas_session";
export const LOGIN_ROUTE = "/login";
export const HOME_ROUTE = "/chat";

/** Only same-origin paths may follow a login, so `next` cannot bounce the owner to another site. */
export function safeNext(next: string | undefined): string {
  return next?.startsWith("/") && !next.startsWith("//") ? next : HOME_ROUTE;
}

export function loginUrl(nextPath: string): string {
  return `${LOGIN_ROUTE}?next=${encodeURIComponent(nextPath)}`;
}
