import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { Member } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { can, normalize, UnknownPermissionError } from "../lib/permissions/set.ts";
import { actorOf, owner } from "./auth.ts";
import { HTTP_NO_CONTENT, readJson, sendData, sendError, sendFieldError, sendPage } from "./http.ts";
import { DEMO_ORG_ID } from "./orgs.ts";

const HTTP_CREATED = 201;
const MS_PER_DAY = 86_400_000;
const INVITE_TTL_DAYS = 7;
const SEEDED_AT = "2026-11-01T08:00:00Z";
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

const seedMember = (over: Partial<Member> & Pick<Member, "email" | "permissions" | "status">): Member => ({
  id: randomUUID(),
  displayName: "",
  invitedBy: owner.id,
  invitedAt: SEEDED_AT,
  inviteExpiresAt: "2026-11-08T08:00:00Z",
  joinedAt: null,
  emailStatus: "sent",
  emailSentAt: SEEDED_AT,
  ...over,
});

const seeded = (): Map<string, Member[]> =>
  new Map([
    [
      DEMO_ORG_ID,
      [
        seedMember({
          email: "an@example.com",
          displayName: "An Nguyen",
          permissions: normalize(["chat.use", "conversations.read"]),
          status: "active",
          joinedAt: "2026-11-02T08:00:00Z",
        }),
        seedMember({
          email: "binh@example.com",
          permissions: normalize(["agents.update"]),
          status: "invited",
          inviteExpiresAt: "2099-01-01T00:00:00Z",
        }),
        seedMember({
          email: "copy@example.com",
          permissions: normalize(["chat.use"]),
          status: "invited",
          inviteExpiresAt: "2099-01-01T00:00:00Z",
          emailStatus: "not_configured",
          emailSentAt: null,
        }),
        seedMember({
          email: "old@example.com",
          permissions: normalize(["chat.use"]),
          status: "expired",
          emailStatus: "failed",
        }),
      ],
    ],
  ]);

let store = seeded();

/** Joins `POST /__mock/reset`. */
export function resetMembers() {
  store = seeded();
}

const membersOf = (orgId: string): Member[] => {
  const rows = store.get(orgId) ?? [];
  store.set(orgId, rows);
  return rows;
};

export function listMembers(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const status = new URL(req.url ?? "/", "http://mock-core").searchParams.get("status");
  const rows = membersOf(orgId)
    .filter((m) => !status || m.status === status)
    .sort((a, b) => a.email.localeCompare(b.email));
  sendPage(req, res, rows, { searchText: (m) => `${m.email} ${m.displayName}` });
}

/** Parses a permissions list: normalized, or null (the caller answers VALIDATION_FAILED on `permissions`). */
function parsePermissions(raw: unknown): string[] | null {
  if (!Array.isArray(raw) || raw.some((code) => typeof code !== "string")) return null;
  try {
    return normalize(raw as string[]);
  } catch (err) {
    if (err instanceof UnknownPermissionError) return null;
    throw err;
  }
}

/** A member can grant only codes they hold (spec 5.4); the platform admin can grant any. */
function exceedsActor(req: IncomingMessage, orgId: string, granted: readonly string[]): boolean {
  const actor = actorOf(req);
  if (actor.kind === "platform_admin") return false;
  const held = actor.memberships.find((m) => m.orgId === orgId)?.permissions ?? [];
  return granted.some((code) => !can(held, code as Parameters<typeof can>[1]));
}

/** Spec 5.4: a member cannot touch their own row or a holder of permissions they lack; the admin is bound by none. */
function refusesActor(req: IncomingMessage, orgId: string, member: Member): boolean {
  const actor = actorOf(req);
  if (actor.kind === "platform_admin") return false;
  return actor.user.email.toLowerCase() === member.email || exceedsActor(req, orgId, member.permissions);
}

export async function inviteMember(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<{ email?: string; permissions?: unknown }>(req);
  const email = typeof body?.email === "string" ? body.email.trim().toLowerCase() : "";
  if (!EMAIL_PATTERN.test(email)) {
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "email", code: "INVALID" }]);
  }
  const permissions = parsePermissions(body?.permissions);
  if (!permissions) {
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "permissions", code: "INVALID" }]);
  }
  if (email === owner.email.toLowerCase()) return sendError(req, res, ErrorCode.MEMBER_IS_PLATFORM_ADMIN);
  const rows = membersOf(orgId);
  if (rows.some((m) => m.email === email)) return sendError(req, res, ErrorCode.MEMBER_ALREADY_EXISTS);
  if (exceedsActor(req, orgId, permissions)) return sendError(req, res, ErrorCode.FORBIDDEN);
  const now = Date.now();
  const created: Member = seedMember({
    email,
    permissions,
    status: "invited",
    invitedBy: actorOf(req).user.id,
    invitedAt: new Date(now).toISOString(),
    inviteExpiresAt: new Date(now + INVITE_TTL_DAYS * MS_PER_DAY).toISOString(),
    emailSentAt: new Date(now).toISOString(),
  });
  rows.push(created);
  sendData(res, created, HTTP_CREATED);
}

export async function patchMember(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  const member = membersOf(orgId).find((m) => m.id === id);
  if (!member) return sendError(req, res, ErrorCode.MEMBER_NOT_FOUND);
  if (refusesActor(req, orgId, member)) return sendError(req, res, ErrorCode.FORBIDDEN);
  const body = await readJson<{ permissions?: unknown }>(req);
  const permissions = parsePermissions(body?.permissions);
  if (!permissions) {
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "permissions", code: "INVALID" }]);
  }
  if (exceedsActor(req, orgId, permissions)) return sendError(req, res, ErrorCode.FORBIDDEN);
  member.permissions = permissions;
  sendData(res, member);
}

export function resendMember(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  const member = membersOf(orgId).find((m) => m.id === id);
  if (!member) return sendError(req, res, ErrorCode.MEMBER_NOT_FOUND);
  if (member.status === "active") return sendError(req, res, ErrorCode.MEMBER_ALREADY_EXISTS);
  const now = Date.now();
  member.status = "invited";
  member.emailStatus = "sent";
  member.emailSentAt = new Date(now).toISOString();
  member.inviteExpiresAt = new Date(now + INVITE_TTL_DAYS * MS_PER_DAY).toISOString();
  sendData(res, member);
}

export function removeMember(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  const rows = membersOf(orgId);
  const index = rows.findIndex((m) => m.id === id);
  const target = rows[index];
  if (!target) return sendError(req, res, ErrorCode.MEMBER_NOT_FOUND);
  if (refusesActor(req, orgId, target)) return sendError(req, res, ErrorCode.FORBIDDEN);
  rows.splice(index, 1);
  res.writeHead(HTTP_NO_CONTENT);
  res.end();
}
