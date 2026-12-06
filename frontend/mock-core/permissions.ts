import type { IncomingMessage, ServerResponse } from "node:http";

import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { can } from "../lib/permissions/set.ts";
import { actorOf, type Actor } from "./auth.ts";
import { sendError } from "./http.ts";

/** What a route needs: any signed-in user, the platform admin only, or an org permission code (`a|b` = either). */
type Need = "session" | "platform" | string;
type OrgRule = { method?: string; pattern: RegExp; need: Need | ((method: string, rest: string) => Need) };

const API_PREFIX = "/api/v1";
const ORG_PATH = /^\/api\/v1\/orgs\/([^/]+)(\/.*)?$/;
const ACTION_BY_METHOD: Record<string, string> = {
  GET: "read",
  HEAD: "read",
  POST: "create",
  PUT: "update",
  PATCH: "update",
  DELETE: "delete",
};
/** Sub-actions that change an existing thing, though they are POSTs. */
const SUB_ACTION = /\/(test|refresh|secret|revoke|oauth\/start|sync)$/;
const byMethod = (group: string) => (method: string) => `${group}.${ACTION_BY_METHOD[method] ?? "update"}`;
/** Sub-actions of a create-style POST (test, refresh, sync, revoke...) change an existing thing, so they need `update`. */
const byMethodSubPostUpdates = (group: string) => (method: string, rest: string) =>
  method === "POST" && SUB_ACTION.test(rest) ? `${group}.update` : byMethod(group)(method);

/** First match wins; an org route that matches nothing is refused, like core's default-deny labels. */
const ORG_RULES: OrgRule[] = [
  { pattern: /^$/, need: (method) => (method === "GET" ? "session" : "platform") },
  { pattern: /^\/(provision|budget|model-roles)(\/.*)?$/, need: "platform" },
  { pattern: /^\/agents\/[^/]+\/mcp-keys(\/.*)?$/, need: byMethodSubPostUpdates("mcp_keys") },
  { pattern: /^\/agents\/[^/]+\/tool-sources\/preview$/, need: "agents.update" },
  { pattern: /^\/agents(\/.*)?$/, need: byMethod("agents") },
  // Core's OwnerOr(conversations.read): chat.use reads its own, conversations.read the others'. The list is scoped, not refused.
  { method: "GET", pattern: /^\/conversations(\/.*)?$/, need: "chat.use|conversations.read" },
  { method: "DELETE", pattern: /^\/conversations\/[^/]+$/, need: "conversations.delete" },
  { pattern: /^\/conversations\/.*$/, need: "chat.use" },
  { pattern: /^\/(chat|runs\/.+)$/, need: "chat.use" },
  { pattern: /^\/apps\/ragx\/knowledge-bases(\/.*)?$/, need: byMethod("knowledge_bases") },
  { pattern: /^\/apps\/ragx\/.*$/, need: "platform" },
  {
    pattern: /^\/knowledge-bases\/.+\/sources(\/.*)?$/,
    need: (method) =>
      method === "GET"
        ? "knowledge_bases.read"
        : method === "DELETE"
          ? "knowledge_bases.delete"
          : "knowledge_bases.update",
  },
  {
    pattern: /^\/google\/.*$/,
    need: (method) => (method === "GET" ? "knowledge_bases.read" : "knowledge_bases.update"),
  },
  {
    pattern: /^\/jobs\/.*$/,
    need: (method) =>
      method === "GET" ? "debug.read" : method === "DELETE" ? "debug.delete" : "debug.update",
  },
  { pattern: /^\/tools\/[^/]+$/, need: "tools.update" },
  { pattern: /^\/tool-calls$/, need: "tools.read" },
  { pattern: /^\/apps\/[^/]+\/versions\/[^/]+\/activate$/, need: "tools.update" },
  { pattern: /^\/apps(\/.*)?$/, need: byMethod("tools") },
  { pattern: /^\/mcp-servers(\/.*)?$/, need: byMethodSubPostUpdates("tools") },
  {
    pattern: /^\/composio(\/.*)?$/,
    need: (method) =>
      method === "GET" ? "tools.read" : method === "DELETE" ? "tools.delete" : "tools.update",
  },
  { method: "POST", pattern: /^\/members\/[^/]+\/resend$/, need: "members.create" },
  { pattern: /^\/members(\/.*)?$/, need: byMethod("members") },
];

const SESSION_ONLY = /^\/api\/v1\/(auth\/.*|apps\/signing-keys)$/;

function needOf(rule: OrgRule, method: string, rest: string): Need {
  return typeof rule.need === "function" ? rule.need(method, rest) : rule.need;
}

/** The refusal for an org route, or null when the member may pass. */
function orgRefusal(actor: Actor, method: string, orgId: string, rest: string): ErrorCode | null {
  const membership = actor.memberships.find((m) => m.orgId === orgId);
  if (!membership) return ErrorCode.NOT_FOUND;
  const rule = ORG_RULES.find((r) => (!r.method || r.method === method) && r.pattern.test(rest));
  if (!rule) return ErrorCode.FORBIDDEN;
  const need = needOf(rule, method, rest);
  if (need === "session") return null;
  if (need === "platform") return ErrorCode.FORBIDDEN;
  const held = need.split("|").some((code) => can(membership.permissions, code as Parameters<typeof can>[1]));
  return held ? null : ErrorCode.FORBIDDEN;
}

function memberRefusal(actor: Actor, method: string, path: string): ErrorCode | null {
  if (!path.startsWith(API_PREFIX) || SESSION_ONLY.test(path)) return null;
  if (path === `${API_PREFIX}/orgs`) return method === "GET" ? null : ErrorCode.FORBIDDEN;
  const org = ORG_PATH.exec(path);
  if (!org) return ErrorCode.FORBIDDEN;
  return orgRefusal(actor, method, decodeURIComponent(org[1] ?? ""), org[2] ?? "");
}

/**
 * Mirrors core's route labels for the routes the web uses: a foreign org is NOT_FOUND, a missing permission FORBIDDEN, a
 * platform route FORBIDDEN for a member. The platform admin passes everywhere. Returns false after answering.
 */
export function authorize(req: IncomingMessage, res: ServerResponse): boolean {
  const actor = actorOf(req);
  if (actor.kind === "platform_admin") return true;
  const path = new URL(req.url ?? "/", "http://mock-core").pathname;
  const refusal = memberRefusal(actor, req.method ?? "GET", path);
  if (refusal) sendError(req, res, refusal);
  return refusal === null;
}
