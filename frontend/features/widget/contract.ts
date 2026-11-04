/** Core's widget registry (contracts/openapi/core.v1.yaml, tag Widgets), org-scoped; an Agent has at most one widget. */
const enc = encodeURIComponent;

export const WIDGET_PATHS = {
  widget: (orgId: string, agentId: string) => `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget`,
  rotateKey: (orgId: string, agentId: string) =>
    `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget/rotate-key`,
  visitors: (orgId: string, agentId: string, cursor?: string) =>
    `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget/visitors${cursor ? `?cursor=${enc(cursor)}` : ""}`,
  visitor: (orgId: string, agentId: string, visitorId: string) =>
    `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget/visitors/${enc(visitorId)}`,
  visitorConversations: (orgId: string, agentId: string, visitorId: string) =>
    `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget/visitors/${enc(visitorId)}/conversations`,
  visitorConversation: (orgId: string, agentId: string, visitorId: string, conversationId: string) =>
    `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/widget/visitors/${enc(visitorId)}/conversations/${enc(conversationId)}`,
} as const;

/** Mirror core's CORE_WIDGET_* defaults and the widgets table CHECKs so the form refuses early; core stays the authority. */
export const WIDGET_MAX_ORIGINS = 20;
export const WIDGET_MAX_GREETING_RUNES = 280;
export const WIDGET_RETENTION_MIN_DAYS = 1;
export const WIDGET_RETENTION_MAX_DAYS = 3650;
/** Core accepts zero (block all spend) and stores caps as numeric(12,4). */
export const WIDGET_CAP_MIN_USD = 0;
export const WIDGET_CAP_MAX_USD = 99_999_999.9999;
/** Hosts for which core accepts a plain-http origin (CORE_WIDGET_DEV_HTTP_HOSTS default). */
export const WIDGET_DEV_HTTP_HOSTS: readonly string[] = ["localhost", "127.0.0.1"];
export const WIDGET_ACCENT_PATTERN = /^#[0-9a-f]{6}$/i;
/** Ports are 1…65535; the URL parser enforces it. */
export const WIDGET_CITATION_VALUES = ["snippet", "viewer"] as const;
export const WIDGET_IDENTITY_VALUES = ["off", "optional", "required"] as const;
export const WIDGET_LOCALE_VALUES = ["vi", "en"] as const;

/** A visitor with no name or email is shown by the start of their id (`vis_` plus a few characters). */
export const VISITOR_SHORT_ID_LENGTH = 10;
