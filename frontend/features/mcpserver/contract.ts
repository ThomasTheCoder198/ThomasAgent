/** Core's MCP key API (contracts/openapi/core.v1.yaml, tag MCP), org- and Agent-scoped. */
const enc = encodeURIComponent;

const base = (orgId: string, agentId: string) => `/api/v1/orgs/${enc(orgId)}/agents/${enc(agentId)}/mcp-keys`;

export const MCP_KEY_PATHS = {
  keys: (orgId: string, agentId: string, cursor?: string) =>
    `${base(orgId, agentId)}${cursor ? `?cursor=${enc(cursor)}` : ""}`,
  key: (orgId: string, agentId: string, keyId: string) => `${base(orgId, agentId)}/${enc(keyId)}`,
  revoke: (orgId: string, agentId: string, keyId: string) => `${base(orgId, agentId)}/${enc(keyId)}/revoke`,
} as const;

/** Mirror core's key bounds so the form refuses early; core stays the authority (backend Task 5). */
export const MCP_KEY_NAME_MAX_RUNES = 80;
export const MCP_RATE_MIN = 1;
export const MCP_RATE_MAX = 600;
/** Rows per page of the key table; the Pager appears above this. */
export const MCP_KEYS_PAGE_SIZE = 10;
/** The "expires" presets; "date" lets the operator pick a day. */
const WEEK_DAYS = 7;
const MONTH_DAYS = 30;
const QUARTER_DAYS = 90;
export const MCP_EXPIRY_DAYS = [WEEK_DAYS, MONTH_DAYS, QUARTER_DAYS] as const;
export const DAY_MS = 86_400_000;
/** A key that expires within this many days is flagged as expiring. */
export const MCP_EXPIRING_SOON_DAYS = 7;
/** Used when an Agent's name has no letters or digits to build a Claude Code server name from. */
export const MCP_FALLBACK_SLUG = "thomas-agent";
