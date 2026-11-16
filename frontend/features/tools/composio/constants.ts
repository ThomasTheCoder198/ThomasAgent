/** Toolkits per catalog page. */
export const COMPOSIO_CATALOG_PAGE_SIZE = 20;

/** Show enabled capacity once the toolkit list is close to full. */
export const COMPOSIO_CAPACITY_NOTICE_RATIO = 0.8;

/** Common Composio category ids offered as a compact filter, in display order. */
export const COMPOSIO_CATEGORIES = [
  "developer-tools",
  "productivity",
  "team-collaboration",
  "documents",
  "project-management",
  "crm",
  "marketing-automation",
  "analytics",
  "ecommerce",
  "artificial-intelligence",
] as const;
export type ComposioCategory = (typeof COMPOSIO_CATEGORIES)[number];
/** The category select's value for "no category filter". */
export const COMPOSIO_ALL_CATEGORIES = "all";

export const COMPOSIO_SCOPES = ["all", "connected"] as const;
export type ComposioScope = (typeof COMPOSIO_SCOPES)[number];

/** While the user authorizes in the popup, the toolkit's own state is read this often... */
export const COMPOSIO_STATE_POLL_MS = 3_000;
/** ...and the wait gives up after this long (the link itself expires sooner on Composio's side). */
export const COMPOSIO_CONNECT_WINDOW_MS = 120_000;

/** The popup's name (reused, so a second Connect does not stack windows) and size. */
export const COMPOSIO_POPUP_NAME = "thomas-composio-connect";
export const COMPOSIO_POPUP_FEATURES = "popup,width=520,height=720";

/** The page Composio returns the user to after authorizing; core builds the absolute URL from its own config. */
export const COMPOSIO_CALLBACK_PATH = "/tools/composio/connected";
/** What that page posts to its opener (same origin only). */
export const COMPOSIO_CONNECTED_MESSAGE = "thomas:composio-connected";
/**
 * The Tool Router's meta tools, which have a readable title and summary in the message catalog (`composio.meta.*`).
 * A name Composio adds later is simply shown as it arrives.
 */
export const COMPOSIO_META_TOOLS = [
  "COMPOSIO_SEARCH_TOOLS",
  "COMPOSIO_GET_TOOL_SCHEMAS",
  "COMPOSIO_MANAGE_CONNECTIONS",
  "COMPOSIO_MULTI_EXECUTE_TOOL",
  "COMPOSIO_REMOTE_BASH_TOOL",
  "COMPOSIO_REMOTE_WORKBENCH",
] as const;
/** Meta tools per page: the whole set fits one page, so the list needs no pager. */
export const COMPOSIO_META_TOOLS_PAGE_SIZE = 10;
/** The catalog logo box, in px: the height of the name line (15px text at 1.6), so a logo reads as a glyph, not a tile. */
export const COMPOSIO_LOGO_PX = 24;
