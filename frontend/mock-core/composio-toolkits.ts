import type { IncomingMessage, ServerResponse } from "node:http";
import type { components } from "../lib/core/api.gen.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { sendData, sendError, sendNoContent, sendPage } from "./http.ts";

type Toolkit = components["schemas"]["ComposioToolkit"];
type Settings = components["schemas"]["ComposioSettings"];
type Account = { status: string; label?: string };

/** The mock's toolkit cap, matching the core default. */
export const MOCK_MAX_TOOLKITS = 50;
const MOCK_LINK_TTL_MS = 600_000;
const NAMED: Pick<Toolkit, "slug" | "name" | "authType" | "categories" | "description">[] = [
  {
    slug: "gmail",
    name: "Gmail",
    authType: "oauth",
    categories: ["email"],
    description: "Send and read email.",
  },
  {
    slug: "github",
    name: "GitHub",
    authType: "oauth",
    categories: ["developer tools"],
    description: "Repositories, issues and pull requests.",
  },
  {
    slug: "slack",
    name: "Slack",
    authType: "oauth",
    categories: ["team collaboration"],
    description: "Messages and channels.",
  },
  {
    slug: "notion",
    name: "Notion",
    authType: "oauth",
    categories: ["productivity"],
    description: "Pages and databases.",
  },
  {
    slug: "mailchimp",
    name: "Mailchimp",
    authType: "api_key",
    categories: ["marketing automation"],
    description: "Email marketing campaigns.",
  },
  {
    slug: "hackernews",
    name: "Hacker News",
    authType: "none",
    categories: ["developer tools"],
    description: "Read the Hacker News front page.",
  },
];
const FILLER = 60;
const catalog: Omit<Toolkit, "state">[] = [
  ...NAMED,
  ...Array.from({ length: FILLER }, (_, i) => ({
    slug: `toolkit_${i + 1}`,
    name: `Toolkit ${i + 1}`,
    authType: "oauth" as const,
    categories: ["productivity"],
    description: `A synthetic toolkit number ${i + 1}.`,
  })),
];
const accounts = new Map<string, Map<string, Account>>();

export function resetToolkitAccounts(orgId?: string) {
  if (orgId) accounts.delete(orgId);
  else accounts.clear();
}

function stateOf(orgId: string, settings: Settings, toolkit: Omit<Toolkit, "state">): Toolkit {
  const account = accounts.get(orgId)?.get(toolkit.slug);
  const enabled = settings.toolkits.includes(toolkit.slug);
  let state: Toolkit["state"] = "available";
  if (account) state = account.status === "ACTIVE" ? "connected" : "needs_reauth";
  else if (enabled && toolkit.authType === "none") state = "enabled";
  return { ...toolkit, state, ...(account?.label ? { accountLabel: account.label } : {}) };
}

function listToolkits(req: IncomingMessage, res: ServerResponse, orgId: string, settings: Settings) {
  const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
  const category = params.get("category");
  const connectedOnly = params.get("connected") === "true";
  const all = catalog
    .filter((toolkit) => !category || toolkit.categories.some((c) => c.replace(/ /g, "-") === category))
    .map((toolkit) => stateOf(orgId, settings, toolkit))
    .filter(
      (toolkit) =>
        !connectedOnly || settings.toolkits.includes(toolkit.slug) || toolkit.state !== "available",
    );
  return sendPage(req, res, all, {
    searchText: (toolkit) => `${toolkit.name} ${toolkit.slug} ${toolkit.description}`,
  });
}

function connect(req: IncomingMessage, res: ServerResponse, orgId: string, settings: Settings, slug: string) {
  const toolkit = catalog.find((item) => item.slug === slug);
  if (!toolkit) return sendError(req, res, ErrorCode.COMPOSIO_TOOLKIT_NOT_FOUND);
  if (!settings.hasKey) return sendError(req, res, ErrorCode.COMPOSIO_NOT_CONFIGURED);
  if (!settings.toolkits.includes(slug)) {
    if (settings.toolkits.length >= MOCK_MAX_TOOLKITS)
      return sendError(req, res, ErrorCode.COMPOSIO_TOOLKIT_LIMIT);
    settings.toolkits = [...settings.toolkits, slug];
    settings.status = "unknown";
  }
  if (toolkit.authType === "none") return sendData(res, { state: "enabled" });
  // The mock "authorizes" at once: the returned page is the app's own callback, which closes itself.
  const orgAccounts = accounts.get(orgId) ?? new Map<string, Account>();
  orgAccounts.set(slug, { status: "ACTIVE", label: "mock@example.test" });
  accounts.set(orgId, orgAccounts);
  const expiresAt = new Date(Date.now() + MOCK_LINK_TTL_MS).toISOString();
  return sendData(res, { url: "/tools/composio/connected", expiresAt });
}

/** `parts` is the path below `/composio/toolkits`: nothing, `<slug>`, `<slug>/connect` or `<slug>/account`. */
export function toolkitRoute(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  settings: Settings,
  parts: string[],
) {
  if (!settings.hasKey) return sendError(req, res, ErrorCode.COMPOSIO_NOT_CONFIGURED);
  const [slug, action] = parts;
  if (!slug) return listToolkits(req, res, orgId, settings);
  const toolkit = catalog.find((item) => item.slug === slug);
  if (req.method === "POST" && action === "connect") return connect(req, res, orgId, settings, slug);
  if (req.method === "DELETE" && action === "account") {
    accounts.get(orgId)?.delete(slug);
    settings.toolkits = settings.toolkits.filter((item) => item !== slug);
    return sendNoContent(res);
  }
  if (!toolkit) return sendError(req, res, ErrorCode.COMPOSIO_TOOLKIT_NOT_FOUND);
  const { state, accountLabel } = stateOf(orgId, settings, toolkit);
  return sendData(res, { state, ...(accountLabel ? { accountLabel } : {}) });
}
