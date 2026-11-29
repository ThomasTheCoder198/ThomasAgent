/** The two page-level tabs of an org's Knowledge Bases page; the active one lives in the URL (`?tab=connectors`). */
export const KB_TABS = ["list", "connectors"] as const;
export type KbTab = (typeof KB_TABS)[number];
export const KB_DEFAULT_TAB: KbTab = "list";
export const KB_TAB_PARAM = "tab";

/** Anything but a known tab value falls back to the list, so a stale or hand-typed link still renders. */
export function parseKbTab(value: string | string[] | undefined | null): KbTab {
  return KB_TABS.find((tab) => tab === value) ?? KB_DEFAULT_TAB;
}

const kbBase = (orgId: string) => `/orgs/${encodeURIComponent(orgId)}/knowledge-bases`;

/** The href of the page on a tab; the default tab has no query. */
export const kbTabHref = (orgId: string, tab: KbTab) =>
  tab === KB_DEFAULT_TAB ? kbBase(orgId) : `${kbBase(orgId)}?${KB_TAB_PARAM}=${tab}`;

/** Where an org's connectors (Google Drive today) are connected; KB pages link here when one is missing. */
export const connectorsHref = (orgId: string) => kbTabHref(orgId, "connectors");
