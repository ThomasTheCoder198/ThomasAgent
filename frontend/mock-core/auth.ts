import { randomBytes, randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { PRESETS } from "../lib/permissions/catalog.gen.ts";
import { mockConfig } from "./config.ts";
import { cookie, HTTP_OK, readCookies, readJson, sendData, sendError } from "./http.ts";
import { DEMO_ORG_ID } from "./orgs.ts";

export const SESSION_COOKIE = "thomas_session";
export const CSRF_COOKIE = "thomas_csrf";
const CSRF_HEADER = "x-csrf-token";
const TOKEN_BYTES = 32;
const MS_PER_SECOND = 1000;

type Session = { csrf: string; expiresAt: number };

export const owner = { id: randomUUID(), email: mockConfig.ownerEmail, displayName: mockConfig.ownerName };
const memberUser = { id: randomUUID(), email: "member@thomas.local", displayName: "Mock member" };

/** Fake-core only: `/__mock/as?as=member&preset=chat_only` sets this cookie (cookies ignore the port, so the web sees it). */
export const MOCK_AS_COOKIE = "thomas_mock_as";
const AS_ADMIN = "admin";
const AS_MEMBER = "member";
const DEFAULT_PRESET = "chat_only";
const HTTP_FOUND = 302;

export type Actor = {
  kind: "platform_admin" | "member";
  user: { id: string; email: string; displayName: string };
  memberships: { orgId: string; permissions: string[] }[];
};

const adminActor: Actor = { kind: "platform_admin", user: owner, memberships: [] };

/** Who the live session acts as: the owner unless the mock cookie asks for a member with a preset (a member of the demo org only). */
export function actorOf(req: IncomingMessage): Actor {
  const [as, presetKey] = (readCookies(req).get(MOCK_AS_COOKIE) ?? AS_ADMIN).split(":");
  const preset = PRESETS.find((candidate) => candidate.key === presetKey);
  if (as !== AS_MEMBER || !preset) return adminActor;
  return {
    kind: "member",
    user: memberUser,
    memberships: [{ orgId: DEMO_ORG_ID, permissions: [...preset.permissions].sort() }],
  };
}
const sessions = new Map<string, Session>();

function currentSession(req: IncomingMessage): Session | undefined {
  const token = readCookies(req).get(SESSION_COOKIE);
  const session = token ? sessions.get(token) : undefined;
  if (session && session.expiresAt > Date.now()) return session;
  return undefined;
}

export function currentUserId(req: IncomingMessage): string | undefined {
  return currentSession(req) ? actorOf(req).user.id : undefined;
}

function clearedSessionCookies(): string[] {
  return [
    cookie(SESSION_COOKIE, "", { maxAge: 0, httpOnly: true }),
    cookie(CSRF_COOKIE, "", { maxAge: 0, httpOnly: false }),
  ];
}

/**
 * Mirrors core: every route except login needs a live session; unsafe methods also need the CSRF header.
 * A session cookie that no longer matches a live session is cleared so the proxy redirects to login.
 */
export function guard(req: IncomingMessage, res: ServerResponse): boolean {
  const session = currentSession(req);
  if (!session) {
    const sentStaleCookie = readCookies(req).has(SESSION_COOKIE);
    sendError(
      req,
      res,
      ErrorCode.UNAUTHENTICATED,
      sentStaleCookie ? { "Set-Cookie": clearedSessionCookies() } : undefined,
    );
    return false;
  }
  const unsafe = !["GET", "HEAD", "OPTIONS"].includes(req.method ?? "GET");
  if (unsafe && req.headers[CSRF_HEADER] !== session.csrf) {
    sendError(req, res, ErrorCode.AUTH_CSRF_INVALID);
    return false;
  }
  return true;
}

export async function login(req: IncomingMessage, res: ServerResponse) {
  const body = await readJson<{ email?: string; password?: string }>(req);
  if (body?.email !== mockConfig.ownerEmail || body.password !== mockConfig.ownerPassword) {
    sendError(req, res, ErrorCode.AUTH_INVALID_CREDENTIALS);
    return;
  }
  const maxAge = mockConfig.sessionTtlSeconds;
  const { cookies, csrf } = sessionCookies(maxAge);
  const expiresAt = Date.now() + maxAge * MS_PER_SECOND;
  // A password login is the admin's (core refuses members here), so it also clears a member switch.
  cookies.push(cookie(MOCK_AS_COOKIE, AS_ADMIN, { maxAge, httpOnly: false }));
  sendData(res, { user: owner, csrfToken: csrf, expiresAt: new Date(expiresAt).toISOString() }, HTTP_OK, {
    "Set-Cookie": cookies,
  });
}

export function providers(_req: IncomingMessage, res: ServerResponse) {
  sendData(res, { google: mockConfig.googleLogin });
}

/** Stands in for Google: sends the browser straight back with the not-invited error the callback would use. */
export function googleStart(_req: IncomingMessage, res: ServerResponse) {
  res.writeHead(HTTP_FOUND, {
    Location: `${mockConfig.webOrigin}/login?error=${ErrorCode.AUTH_NOT_INVITED}`,
  });
  res.end();
}

export function me(req: IncomingMessage, res: ServerResponse) {
  const { user, kind, memberships } = actorOf(req);
  sendData(res, { user, kind, memberships });
}

function sessionCookies(maxAge: number): { cookies: string[]; token: string; csrf: string } {
  const token = randomBytes(TOKEN_BYTES).toString("base64url");
  const csrf = randomBytes(TOKEN_BYTES).toString("base64url");
  sessions.set(token, { csrf, expiresAt: Date.now() + maxAge * MS_PER_SECOND });
  return {
    token,
    csrf,
    cookies: [
      cookie(SESSION_COOKIE, token, { maxAge, httpOnly: true }),
      cookie(CSRF_COOKIE, csrf, { maxAge, httpOnly: false }),
    ],
  };
}

function isValidSwitch(as: string | null, preset: string): as is typeof AS_ADMIN | typeof AS_MEMBER {
  return (as === AS_ADMIN || as === AS_MEMBER) && PRESETS.some((candidate) => candidate.key === preset);
}

const isHttpUrl = (value: string | null): value is string =>
  value !== null && URL.canParse(value) && /^https?:$/.test(new URL(value).protocol);

/**
 * `GET /__mock/as?as=member|admin[&preset=chat_only|content_editor|org_admin][&next=<url>]`: signs in (no password) as the
 * owner or as a member of the demo org, so `npm run dev:mock` can show the member view. Open it on the fake core's port,
 * with `next` pointing at the web; `next` makes it redirect.
 */
export function switchActor(req: IncomingMessage, res: ServerResponse) {
  const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
  const as = params.get("as");
  const preset = params.get("preset") ?? DEFAULT_PRESET;
  if (!isValidSwitch(as, preset)) {
    sendError(req, res, ErrorCode.VALIDATION_FAILED);
    return;
  }
  const maxAge = mockConfig.sessionTtlSeconds;
  const value = as === AS_MEMBER ? `${AS_MEMBER}:${preset}` : AS_ADMIN;
  const setCookie = [
    ...sessionCookies(maxAge).cookies,
    cookie(MOCK_AS_COOKIE, value, { maxAge, httpOnly: false }),
  ];
  const next = params.get("next");
  if (isHttpUrl(next)) {
    res.writeHead(HTTP_FOUND, { Location: next, "Set-Cookie": setCookie });
    res.end();
    return;
  }
  sendData(res, { as, preset: as === AS_MEMBER ? preset : null }, HTTP_OK, { "Set-Cookie": setCookie });
}

export function logout(req: IncomingMessage, res: ServerResponse) {
  const token = readCookies(req).get(SESSION_COOKIE);
  if (token) sessions.delete(token);
  sendData(res, { status: "ok" }, HTTP_OK, { "Set-Cookie": clearedSessionCookies() });
}
