import { NextResponse, type NextRequest } from "next/server";

import { LOGIN_ROUTE, SESSION_COOKIE } from "@/features/auth/paths";
import { CURRENT_ORG_COOKIE, CURRENT_ORG_COOKIE_OPTIONS } from "@/features/orgs/contract";
import { orgIdFromPath } from "@/features/orgs/current";
import { PATHNAME_HEADER } from "@/lib/request-path";

export function proxy(request: NextRequest) {
  if (request.nextUrl.pathname === LOGIN_ROUTE) {
    const hasCredentials =
      request.nextUrl.searchParams.has("email") || request.nextUrl.searchParams.has("password");
    // A server action (the language menu) is a POST too; only a native form submission can carry the typed password.
    const nativePost = request.method === "POST" && !request.headers.has(SERVER_ACTION_HEADER);
    if (hasCredentials || nativePost) {
      // Discard native submissions without reading their body; 303 changes the follow-up to GET.
      const response = NextResponse.redirect(new URL(LOGIN_ROUTE, request.url), HTTP_SEE_OTHER);
      response.headers.set("Cache-Control", "no-store");
      response.headers.set("Referrer-Policy", "no-referrer");
      return response;
    }
    return NextResponse.next();
  }
  if (!request.cookies.has(SESSION_COOKIE)) {
    const url = new URL(LOGIN_ROUTE, request.url);
    url.searchParams.set("next", request.nextUrl.pathname);
    return NextResponse.redirect(url);
  }
  // Server components cannot read the current path; forward it as a request header for the workspace layout.
  const headers = new Headers(request.headers);
  headers.set(PATHNAME_HEADER, request.nextUrl.pathname);
  const response = NextResponse.next({ request: { headers } });
  const orgId = orgIdFromPath(request.nextUrl.pathname);
  if (orgId) {
    // Remember the org for pages outside /orgs (the sidebar link, /knowledge-bases); core still checks every request.
    response.cookies.set(CURRENT_ORG_COOKIE, orgId, CURRENT_ORG_COOKIE_OPTIONS);
  }
  return response;
}

const HTTP_SEE_OTHER = 303;
/** The header Next puts on the POST of a server action. */
const SERVER_ACTION_HEADER = "next-action";

/**
 * Everything except API calls, static assets and the installable-app files runs the session check. The manifest,
 * icons, service worker (`/serwist/sw.js`) and the offline page must load for a logged-out browser, or install and the
 * offline fallback would get the login redirect instead.
 */
export const config = {
  matcher: [
    "/login",
    "/((?!api|login|_next/static|_next/image|favicon.ico|robots.txt|manifest.webmanifest|icon.png|apple-icon.png|icons/|serwist/|offline$).*)",
  ],
};
