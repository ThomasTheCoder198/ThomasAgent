import { createServer, type IncomingMessage, type ServerResponse } from "node:http";

import { ErrorCode } from "../lib/errors/codes.gen.ts";
import * as tools from "./tools.ts";
import { mcpRoute, resetMcp } from "./mcp.ts";
import { createKey, listKeys, patchKey, resetMcpKeys, revokeKey, setMcpKeyMode } from "./mcp-keys.ts";
import { composioRoute, resetComposio } from "./composio.ts";
import { agentToolSources, resetToolSources } from "./agent-tool-sources.ts";
import * as attachments from "./attachments.ts";
import * as google from "./google.ts";
import { createAgent, deleteAgent, getAgent, listAgents, patchAgent, resetAgents } from "./agents.ts";
import { actorOf, googleStart, guard, login, logout, me, providers, switchActor } from "./auth.ts";
import { authorize } from "./permissions.ts";
import {
  inviteMember,
  listMembers,
  patchMember,
  removeMember,
  resendMember,
  resetMembers,
} from "./members.ts";
import {
  getBudget,
  getOrgBudget,
  putBudget,
  putOrgBudget,
  raiseOrgToday,
  raiseToday,
  resetBudget,
} from "./budget.ts";
import { resetCatalog, roles } from "./catalog.ts";
import { chat, resetRuns, steerMock, stopRun } from "./chat/handler.ts";
import { mockConfig } from "./config.ts";
import { getObjectResponse, postObject, preflight } from "./fake-s3.ts";
import {
  deletableBy,
  deleteConversation,
  getConversation,
  listConversations,
  resetConversations,
  type Viewer,
} from "./conversations.ts";
import { sendData, sendError, sendNoContent, sendPage } from "./http.ts";
import { getInspector, resetInspector } from "./inspector.ts";
import {
  discardDeadLetter,
  getIngestSummary,
  listDeadLetters,
  replayDeadLetters,
  resetJobs,
} from "./jobs.ts";
import { ragxProxy, resetKnowledgeBases } from "./knowledge-bases.ts";
import { getUsage } from "./usage.ts";
import { createOrg, getOrg, listOrgs, patchOrg, provisionOrg, resetOrgs } from "./orgs.ts";
import {
  createProvider,
  createModel,
  deleteProvider,
  deleteRole,
  listModels,
  listOrgRoles,
  listProviders,
  patchModel,
  deleteModel,
  patchProvider,
  putRole,
  syncProvider,
  testModel,
  testProvider,
} from "./registry.ts";

type Handler = (req: IncomingMessage, res: ServerResponse, params: string[]) => unknown;
type Route = { method: string; pattern: RegExp; handler: Handler; public?: boolean };

const PROXY_METHODS = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"] as const;
const RAGX_PROXY_PATTERN = /^\/api\/v1\/orgs\/([^/]+)\/apps\/ragx\/(.+)$/;
const ORG = "/api/v1/orgs/([^/]+)";
/** Core pages conversations 30 at a time (max 100). */
const CONVERSATION_PAGE_LIMIT = 30;
const CONVERSATION_MAX_LIMIT = 100;
/** Who reads the conversations: the session's actor. Its permissions scope the list, as in core. */
const viewerOf = (req: IncomingMessage): Viewer => ({ actor: actorOf(req) });
/** A path segment as the client meant it. */
const decoded = (raw: string | undefined) => decodeURIComponent(raw ?? "");

const routes: Route[] = [
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/apps/([^/]+)/(tools|versions)$`),
    handler: (q, r, [o, id, collection]) =>
      tools.appCollection(q, r, decoded(o), decoded(id), collection ?? ""),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/messages$`),
    handler: (q, r, [o, id]) => {
      const found = getConversation(decoded(o), decoded(id), viewerOf(q));
      return found
        ? sendPage(q, r, found.messages.slice().reverse(), {
            defaultLimit: CONVERSATION_PAGE_LIMIT,
            maxLimit: CONVERSATION_MAX_LIMIT,
          })
        : sendError(q, r, ErrorCode.CONVERSATION_NOT_FOUND);
    },
  },
  ...["GET", "PUT", "POST", "DELETE"].map((method) => ({
    method,
    pattern: new RegExp(
      `^${ORG}/composio(?:/(refresh|accounts|tools|toolkits(?:/[a-z0-9_]+(?:/(?:connect|account))?)?))?$`,
    ),
    handler: (q: IncomingMessage, r: ServerResponse, [o, action]: string[]) =>
      composioRoute(q, r, decoded(o), action),
  })),
  ...(["GET", "POST", "PUT", "DELETE"] as const).map((method) => ({
    method,
    pattern: new RegExp(`^${ORG}/mcp-servers(?:/([^/]+)(?:/(test|refresh|secret|oauth/start|tools))?)?$`),
    handler: (q: IncomingMessage, r: ServerResponse, [o, id, action]: string[]) =>
      mcpRoute(q, r, decoded(o), id ? decoded(id) : undefined, action),
  })),
  ...["GET", "PUT"].map((method) => ({
    method,
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/tool-sources$`),
    handler: (q: IncomingMessage, r: ServerResponse, [o, id]: string[]) =>
      agentToolSources(q, r, decoded(o), decoded(id)),
  })),
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/source-options$`),
    handler: (q: IncomingMessage, r: ServerResponse, [o, id]: string[]) =>
      agentToolSources(q, r, decoded(o), decoded(id)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/tool-sources/preview$`),
    handler: (q: IncomingMessage, r: ServerResponse, [o, id]: string[]) =>
      agentToolSources(q, r, decoded(o), decoded(id)),
  },
  { method: "GET", pattern: /^\/api\/v1\/apps\/signing-keys$/, handler: tools.signingKeys },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/apps$`),
    handler: (q, r, [o]) => tools.listApps(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/apps$`),
    handler: (q, r, [o]) => tools.uploadApp(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/apps/([^/]+)$`),
    handler: (q, r, [o, id]) => tools.getApp(q, r, decoded(o), decoded(id)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/apps/([^/]+)$`),
    handler: (q, r, [o, id]) => tools.deleteApp(q, r, decoded(o), decoded(id)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/apps/([^/]+)/versions/([^/]+)/activate$`),
    handler: (q, r, [o, id, version]) =>
      tools.activateVersion(q, r, decoded(o), decoded(id), decoded(version)),
  },
  {
    method: "PATCH",
    pattern: new RegExp(`^${ORG}/tools/([^/]+)$`),
    handler: (q, r, [o, id]) => tools.updateTool(q, r, decoded(o), decoded(id)),
  },
  { method: "GET", pattern: new RegExp(`^${ORG}/tool-calls$`), handler: tools.toolCalls },
  { method: "POST", pattern: /^\/api\/v1\/auth\/login$/, handler: login, public: true },
  { method: "GET", pattern: /^\/api\/v1\/auth\/providers$/, handler: providers, public: true },
  { method: "GET", pattern: /^\/api\/v1\/auth\/google\/start$/, handler: googleStart, public: true },
  // Fake-core only: signs in as the owner or as a demo-org member (`?as=member&preset=chat_only`), no password.
  { method: "GET", pattern: /^\/__mock\/as$/, handler: switchActor, public: true },
  // Fake-core only, outside /api/v1 so the web app can never reach it: e2e restores seeded state per test.
  {
    method: "POST",
    pattern: /^\/__mock\/reset$/,
    handler: (req, res) => {
      const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
      const agent = params.get("agent") ?? undefined;
      // Scoped resets (one seeded Agent by name; the model catalog) leave everything else alone: other specs
      // run in parallel against the same fake, and the full reset does not touch the catalog for the same reason.
      if (params.has("mcp")) resetMcp(params.get("orgId") ?? undefined, params.get("prefix") ?? undefined);
      else if (params.has("catalog")) resetCatalog();
      else if (params.has("budget")) resetBudget();
      else if (params.has("jobs")) resetJobs();
      else if (agent) resetAgents(agent);
      else {
        resetOrgs();
        resetMembers();
        tools.resetTools();
        resetMcp();
        resetMcpKeys();
        resetComposio();
        resetKnowledgeBases();
        resetAgents();
        resetToolSources();
        resetConversations();
        attachments.resetAttachments();
        google.resetGoogle();
        resetRuns();
        resetInspector();
        resetJobs();
      }
      sendData(res, { status: "reset" });
    },
    public: true,
  },
  {
    method: "POST",
    pattern: /^\/__mock\/mcp-keys$/,
    handler: (req, res) => {
      const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
      setMcpKeyMode(params.get("mode"));
      sendData(res, { status: "set" });
    },
    public: true,
  },
  {
    method: "POST",
    pattern: /^\/__mock\/tool-calls-seed$/,
    handler: (req, res) => {
      const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
      const appId = tools.appIdBySlug(params.get("orgId") ?? "", params.get("slug") ?? "");
      if (appId) tools.seedToolCalls(appId, Number(params.get("count") ?? 1));
      sendData(res, { status: appId ? "seeded" : "no-app" });
    },
    public: true,
  },
  {
    method: "POST",
    pattern: /^\/__mock\/composio-reset$/,
    handler: (req, res) => {
      const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
      resetComposio(params.get("orgId") ?? undefined, params.get("status") ?? undefined);
      sendData(res, { status: "reset" });
    },
    public: true,
  },
  // The fake S3 is public and outside /api/v1, like MinIO: the browser posts and fetches bytes here directly.
  { method: "OPTIONS", pattern: /^\/__mock\/s3\/kb-raw(?:\/.*)?$/, handler: preflight, public: true },
  { method: "POST", pattern: /^\/__mock\/s3\/kb-raw$/, handler: postObject, public: true },
  {
    method: "GET",
    pattern: /^\/__mock\/s3\/kb-raw\/(.+)$/,
    handler: (req, res, [key]) => getObjectResponse(req, res, key ?? ""),
    public: true,
  },
  {
    method: "POST",
    pattern: /^\/__mock\/google$/,
    handler: (req, res) => {
      google.setGoogleState(new URL(req.url ?? "/", "http://mock-core").searchParams);
      sendData(res, { status: "set" });
    },
    public: true,
  },
  // Stands in for Google's consent screen; the session cookie is the web's, so it is public here.
  { method: "GET", pattern: /^\/__mock\/google\/consent$/, handler: google.consent, public: true },
  // Chat attachments go to their own bucket (M5 5.2), posted by the browser like KB files.
  { method: "OPTIONS", pattern: /^\/__mock\/s3\/chat-attachments$/, handler: preflight, public: true },
  { method: "POST", pattern: /^\/__mock\/s3\/chat-attachments$/, handler: postObject, public: true },
  { method: "GET", pattern: /^\/api\/v1\/auth\/me$/, handler: me },
  { method: "POST", pattern: /^\/api\/v1\/auth\/logout$/, handler: logout },
  // Platform routes (R11): session only, no org in the path.
  { method: "GET", pattern: /^\/api\/v1\/budget$/, handler: getBudget },
  { method: "PUT", pattern: /^\/api\/v1\/budget$/, handler: putBudget },
  { method: "POST", pattern: /^\/api\/v1\/budget\/raise-today$/, handler: raiseToday },
  {
    method: "GET",
    pattern: /^\/api\/v1\/usage(?:\/(days|models|roles|tools))?$/,
    handler: (q, r, [group]) => getUsage(q, r, group),
  },
  { method: "GET", pattern: /^\/api\/v1\/models$/, handler: listModels },
  { method: "POST", pattern: /^\/api\/v1\/models$/, handler: createModel },
  {
    method: "PATCH",
    pattern: /^\/api\/v1\/models\/([^/]+)$/,
    handler: (q, r, [id]) => patchModel(q, r, decoded(id)),
  },
  {
    method: "DELETE",
    pattern: /^\/api\/v1\/models\/([^/]+)$/,
    handler: (q, r, [id]) => deleteModel({ req: q, res: r }, decoded(id)),
  },
  {
    method: "POST",
    pattern: /^\/api\/v1\/models\/([^/]+)\/test$/,
    handler: (q, r, [id]) => testModel({ req: q, res: r }, decoded(id)),
  },
  { method: "GET", pattern: /^\/api\/v1\/providers$/, handler: listProviders },
  { method: "POST", pattern: /^\/api\/v1\/providers$/, handler: createProvider },
  {
    method: "PATCH",
    pattern: /^\/api\/v1\/providers\/([^/]+)$/,
    handler: (q, r, [id]) => patchProvider(q, r, decoded(id)),
  },
  {
    method: "DELETE",
    pattern: /^\/api\/v1\/providers\/([^/]+)$/,
    handler: (q, r, [id]) => deleteProvider({ req: q, res: r }, decoded(id)),
  },
  {
    method: "POST",
    pattern: /^\/api\/v1\/providers\/([^/]+)\/sync$/,
    handler: (q, r, [id]) => syncProvider({ req: q, res: r }, decoded(id)),
  },
  {
    method: "POST",
    pattern: /^\/api\/v1\/providers\/([^/]+)\/test$/,
    handler: (q, r, [id]) => testProvider({ req: q, res: r }, decoded(id)),
  },
  { method: "GET", pattern: /^\/api\/v1\/model-roles$/, handler: (_q, res) => sendData(res, roles) },
  {
    method: "PUT",
    pattern: /^\/api\/v1\/model-roles\/([^/]+)$/,
    handler: (q, r, [role]) => putRole(q, r, decoded(role)),
  },
  {
    method: "DELETE",
    pattern: /^\/api\/v1\/model-roles\/([^/]+)$/,
    handler: (q, r, [role]) => deleteRole({ req: q, res: r }, decoded(role)),
  },
  { method: "GET", pattern: /^\/api\/v1\/orgs$/, handler: listOrgs },
  { method: "POST", pattern: /^\/api\/v1\/orgs$/, handler: createOrg },
  {
    method: "GET",
    pattern: /^\/api\/v1\/orgs\/([^/]+)$/,
    handler: (req, res, [id]) => getOrg(req, res, decoded(id)),
  },
  {
    method: "PATCH",
    pattern: /^\/api\/v1\/orgs\/([^/]+)$/,
    handler: (req, res, [id]) => patchOrg(req, res, decoded(id)),
  },
  {
    method: "POST",
    pattern: /^\/api\/v1\/orgs\/([^/]+)\/provision$/,
    handler: (req, res, [id]) => provisionOrg(req, res, decoded(id)),
  },
  // The org's own budget caps (M6 6.2-5), behind RequireOrg in core.
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/budget$`),
    handler: (q, r, [o]) => getOrgBudget(q, r, decoded(o)),
  },
  {
    method: "PUT",
    pattern: new RegExp(`^${ORG}/budget$`),
    handler: (q, r, [o]) => putOrgBudget(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/budget/raise-today$`),
    handler: (q, r, [o]) => raiseOrgToday(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/members$`),
    handler: (q, r, [o]) => listMembers(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/members$`),
    handler: (q, r, [o]) => inviteMember(q, r, decoded(o)),
  },
  {
    method: "PATCH",
    pattern: new RegExp(`^${ORG}/members/([^/]+)$`),
    handler: (q, r, [o, id]) => patchMember(q, r, decoded(o), decoded(id)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/members/([^/]+)/resend$`),
    handler: (q, r, [o, id]) => resendMember(q, r, decoded(o), decoded(id)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/members/([^/]+)$`),
    handler: (q, r, [o, id]) => removeMember(q, r, decoded(o), decoded(id)),
  },
  // Core's generic app proxy to ragx: every method, one pattern, dispatched like ragx would.
  ...PROXY_METHODS.map((method): Route => ({ method, pattern: RAGX_PROXY_PATTERN, handler: ragxProxy })),
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/agents$`),
    handler: (q, r, [o]) => listAgents(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/agents$`),
    handler: (q, r, [o]) => createAgent(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)$`),
    handler: (q, r, [o, id]) => getAgent(q, r, decoded(o), decoded(id)),
  },
  {
    method: "PATCH",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)$`),
    handler: (q, r, [o, id]) => patchAgent(q, r, decoded(o), decoded(id)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)$`),
    handler: (q, r, [o, id]) => deleteAgent(q, r, decoded(o), decoded(id)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/mcp-keys$`),
    handler: (q, r, [o, a]) => listKeys(q, r, decoded(o), decoded(a)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/mcp-keys$`),
    handler: (q, r, [o, a]) => createKey(q, r, decoded(o), decoded(a)),
  },
  {
    method: "PATCH",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/mcp-keys/([^/]+)$`),
    handler: (q, r, [o, a, k]) => patchKey(q, r, decoded(o), decoded(a), decoded(k)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/agents/([^/]+)/mcp-keys/([^/]+)/revoke$`),
    handler: (q, r, [o, a, k]) => revokeKey(q, r, decoded(o), decoded(a), decoded(k)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations$`),
    handler: (q, r, [o]) =>
      sendPage(q, r, listConversations(decoded(o), viewerOf(q)), {
        defaultLimit: CONVERSATION_PAGE_LIMIT,
        maxLimit: CONVERSATION_MAX_LIMIT,
      }),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)$`),
    handler: (q, r, [o, id]) => {
      const found = getConversation(decoded(o), decoded(id), viewerOf(q));
      return found
        ? sendData(r, { ...found, messages: found.messages.slice(-CONVERSATION_PAGE_LIMIT) })
        : sendError(q, r, ErrorCode.CONVERSATION_NOT_FOUND);
    },
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)$`),
    handler: (q, r, [o, id]) => {
      const org = decoded(o);
      const convId = decoded(id);
      if (!getConversation(org, convId, viewerOf(q)))
        return sendError(q, r, ErrorCode.CONVERSATION_NOT_FOUND);
      if (!deletableBy(org, convId, actorOf(q))) return sendError(q, r, ErrorCode.FORBIDDEN);
      deleteConversation(org, convId);
      return sendNoContent(r);
    },
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments$`),
    handler: (q, r, [o, c]) => attachments.listAttachments(q, r, decoded(o), decoded(c)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments$`),
    handler: (q, r, [o, c]) => attachments.createAttachment(q, r, decoded(o), decoded(c)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)$`),
    handler: (q, r, [o, c, a]) => attachments.getAttachment(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)$`),
    handler: (q, r, [o, c, a]) => attachments.deleteAttachment(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)/confirm$`),
    handler: (q, r, [o, c, a]) => attachments.confirmAttachment(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)/image$`),
    handler: (q, r, [o, c, a]) => attachments.getAttachmentImage(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)/content$`),
    handler: (q, r, [o, c, a]) => attachments.getAttachmentContent(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/conversations/([^/]+)/attachments/([^/]+)/save-to-kb$`),
    handler: (q, r, [o, c, a]) => attachments.saveAttachmentToKb(q, r, decoded(o), decoded(c), decoded(a)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/google/connection$`),
    handler: (q, r, [o]) => google.getConnection(q, r, decoded(o)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/google/connection$`),
    handler: (q, r, [o]) => google.disconnect(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/google/oauth/start$`),
    handler: (q, r, [o]) => google.startAuth(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/google/picker-config$`),
    handler: (q, r, [o]) => google.pickerConfig(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/knowledge-bases/([^/]+)/sources$`),
    handler: (q, r, [o, k]) => google.listSources(q, r, decoded(o), decoded(k)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/knowledge-bases/([^/]+)/sources$`),
    handler: (q, r, [o, k]) => google.addSource(q, r, decoded(o), decoded(k)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/knowledge-bases/([^/]+)/sources/([^/]+)/sync$`),
    handler: (q, r, [o, k, s]) => google.syncSource(q, r, decoded(o), decoded(k), decoded(s)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/knowledge-bases/([^/]+)/sources/([^/]+)$`),
    handler: (q, r, [o, k, s]) => google.deleteSource(q, r, decoded(o), decoded(k), decoded(s)),
  },
  { method: "POST", pattern: new RegExp(`^${ORG}/chat$`), handler: (q, r, [o]) => chat(q, r, decoded(o)) },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/runs/([^/]+)/stop$`),
    handler: (q, r, [o, id]) => stopRun(q, r, decoded(o), decoded(id)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/runs/([^/]+)/steer$`),
    handler: (q, r, [o, id]) => steerMock(q, r, decoded(o), decoded(id)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/runs/([^/]+)/inspector$`),
    handler: (q, r, [o, id]) => getInspector(q, r, decoded(o), decoded(id)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/jobs/dead-letters$`),
    handler: (q, r, [o]) => listDeadLetters(q, r, decoded(o)),
  },
  {
    method: "POST",
    pattern: new RegExp(`^${ORG}/jobs/dead-letters/replay$`),
    handler: (q, r, [o]) => replayDeadLetters(q, r, decoded(o)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/jobs/dead-letters/([^/]+)/([^/]+)$`),
    handler: (q, r, [o, source, entry]) =>
      discardDeadLetter(q, r, decoded(o), decoded(source), decoded(entry)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/jobs/ingest-summary$`),
    handler: (q, r, [o]) => getIngestSummary(q, r, decoded(o)),
  },
  {
    method: "GET",
    pattern: new RegExp(`^${ORG}/model-roles$`),
    handler: (q, r, [o]) => listOrgRoles({ req: q, res: r }, decoded(o)),
  },
  {
    method: "PUT",
    pattern: new RegExp(`^${ORG}/model-roles/([^/]+)$`),
    handler: (q, r, [o, role]) => putRole(q, r, decoded(role), decoded(o)),
  },
  {
    method: "DELETE",
    pattern: new RegExp(`^${ORG}/model-roles/([^/]+)$`),
    handler: (q, r, [o, role]) => deleteRole({ req: q, res: r }, decoded(role), decoded(o)),
  },
];

async function dispatch(req: IncomingMessage, res: ServerResponse) {
  const path = new URL(req.url ?? "/", "http://mock-core").pathname;
  for (const route of routes) {
    const match = route.pattern.exec(path);
    if (!match || route.method !== req.method) continue;
    if (!route.public && !(guard(req, res) && authorize(req, res))) return;
    await route.handler(req, res, match.slice(1));
    return;
  }
  sendError(req, res, ErrorCode.NOT_FOUND);
}

createServer((req, res) => {
  dispatch(req, res).catch((err: unknown) => {
    console.error("mock-core: unhandled", err);
    if (!res.headersSent) sendError(req, res, ErrorCode.INTERNAL_ERROR);
  });
}).listen(mockConfig.port, () => {
  console.log(`mock-core listening on http://localhost:${mockConfig.port} (owner: ${mockConfig.ownerEmail})`);
});
