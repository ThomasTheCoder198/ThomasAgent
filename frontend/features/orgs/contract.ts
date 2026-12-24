import type { components } from "@/lib/core/api.gen";

import { ONE_YEAR_SECONDS } from "@/lib/cookie";
import { validateDisplayName, type NameProblem } from "@/lib/validation";

/** Core's organizations API (contracts/openapi/core.v1.yaml, tag Organizations). */
export type Organization = components["schemas"]["Organization"];
export type RagxStatus = Organization["ragxStatus"];

export type OrganizationInput = { name: string; externalParsing: boolean };

export const ORG_PATHS = {
  orgs: "/api/v1/orgs",
  org: (id: string) => `/api/v1/orgs/${encodeURIComponent(id)}`,
  restore: (id: string) => `/api/v1/orgs/${encodeURIComponent(id)}/restore`,
  provision: (id: string) => `/api/v1/orgs/${encodeURIComponent(id)}/provision`,
} as const;

/** The platform tenant: the operator's own org, which cannot be deleted. */
export const PLATFORM_ORG_ID = "default";
/** How often the switcher re-reads while an org is being deleted. */
export const ORG_DELETION_POLL_MS = 3000;

/** UI memory of the last org viewed; core re-checks the org on every request, so this never grants access. */
export const CURRENT_ORG_COOKIE = "thomas_org";
export const SECONDS_PER_DAY = 86_400;
/** One place for the cookie's attributes: `proxy.ts` (an org page was opened) and `switchOrg` (the switcher) both write it. */
export const CURRENT_ORG_COOKIE_OPTIONS = {
  path: "/",
  sameSite: "lax",
  httpOnly: true,
  maxAge: ONE_YEAR_SECONDS,
} as const;
/** Core's limit (organization/service maxNameLength, ragx OrgProvision.name). */
export const ORG_NAME_MAX_LENGTH = 200;

export const orgHome = (id: string) => `/orgs/${encodeURIComponent(id)}/knowledge-bases`;

/** Where the switcher lands the operator in the picked org: a new chat, or the Knowledge Base list when they were there. */
export type SwitchTarget = "chat" | "knowledge-bases";
export const NEW_CHAT_ROUTE = "/chat";
/** The web route of one conversation (not core's API path). */
export const conversationRoute = (id: string) => `${NEW_CHAT_ROUTE}/${encodeURIComponent(id)}`;

/** The Knowledge Bases section is `/orgs/{id}/...` and `/knowledge-bases`; the switcher keeps the operator in it. */
export const switchTargetFor = (pathname: string): SwitchTarget =>
  pathname === "/knowledge-bases" || pathname.startsWith("/knowledge-bases/") || pathname.startsWith("/orgs/")
    ? "knowledge-bases"
    : "chat";

export type OrgNameProblem = NameProblem;

export const validateOrgName = (raw: string): OrgNameProblem | null =>
  validateDisplayName(raw, ORG_NAME_MAX_LENGTH);
