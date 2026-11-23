import type { KbSource } from "@/lib/core/types";

export type { GoogleAuthStart, GoogleConnection, GooglePickerConfig, KbSource } from "@/lib/core/types";

const org = (orgId: string) => `/api/v1/orgs/${encodeURIComponent(orgId)}`;
const sources = (orgId: string, kbId: string) =>
  `${org(orgId)}/knowledge-bases/${encodeURIComponent(kbId)}/sources`;

/** Core's Google routes (M5 R11): one connection per org, Docs and Sheets linked per KB. */
export const GOOGLE_PATHS = {
  connection: (orgId: string) => `${org(orgId)}/google/connection`,
  start: (orgId: string) => `${org(orgId)}/google/oauth/start`,
  pickerConfig: (orgId: string) => `${org(orgId)}/google/picker-config`,
  sources,
  source: (orgId: string, kbId: string, id: string) => `${sources(orgId, kbId)}/${encodeURIComponent(id)}`,
  sync: (orgId: string, kbId: string, id: string) => `${sources(orgId, kbId)}/${encodeURIComponent(id)}/sync`,
} as const;

/** Where core sends the popup after Google (`CORE_GOOGLE_CONNECTED_URL`), and what that page posts to its opener. */
export const GOOGLE_CONNECTED_PATH = "/google/connected";
export const GOOGLE_CONNECTED_MESSAGE = "google-connected";
export type GoogleConnectedMessage = { type: typeof GOOGLE_CONNECTED_MESSAGE; status: string; code?: string };
/** The `status` query value core sends on success; anything else is a failure with `code`. */
export const GOOGLE_CONNECTED_STATUS = "connected";

/** The Settings row's anchor; `scope=org` opens the org tab, where the row lives. */
export const GOOGLE_SETTINGS_ANCHOR = "google-drive";
export const GOOGLE_SETTINGS_HREF = `/settings?scope=org#${GOOGLE_SETTINGS_ANCHOR}`;

/** The popup's name (reused, so a second Connect does not stack windows) and size. */
export const GOOGLE_POPUP_NAME = "thomas-google-connect";
export const GOOGLE_POPUP_FEATURES = "popup,width=520,height=720";
/** How often the page checks whether the user closed the popup without finishing. */
export const GOOGLE_POPUP_WATCH_MS = 1000;

/** While a source syncs, its list is read this often, for at most this long (as the KB file list polls). */
export const SOURCE_POLL_MS = 3000;
export const SOURCE_POLL_MAX_MS = 120_000;

/** Google's Picker loader and the two Drive types a KB source may be. */
export const GOOGLE_API_SCRIPT = "https://apis.google.com/js/api.js";
export const PICKER_MIME_TYPES = [
  "application/vnd.google-apps.document",
  "application/vnd.google-apps.spreadsheet",
];

const DOCS_ORIGIN = "https://docs.google.com";
const DOCS_PATH: Readonly<Record<KbSource["kind"], string>> = {
  google_doc: "document",
  google_sheet: "spreadsheets",
};

/** The file in Google, built from its Drive id and kind (never from server text). */
export const driveUrl = (source: Pick<KbSource, "kind" | "driveFileId">) =>
  `${DOCS_ORIGIN}/${DOCS_PATH[source.kind]}/d/${encodeURIComponent(source.driveFileId)}/edit`;
