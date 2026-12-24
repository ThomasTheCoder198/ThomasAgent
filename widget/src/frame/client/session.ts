import type { VisitorSession, VisitorSessionInput } from "../../types";
import { HTTP_UNAUTHORIZED, requestHeaders, responseError, widgetPath, WidgetError } from "./api";
import type { Locale } from "./api";
import { ErrorCode } from "./error-codes";

const MILLISECONDS_PER_SECOND = 1000;
const TOKEN_REFRESH_SECONDS = 60;
export const TOKEN_REFRESH_MARGIN_MS = TOKEN_REFRESH_SECONDS * MILLISECONDS_PER_SECOND;
export const STORAGE_PREFIX = "thomas-widget:";
export const FRAME_META_SELECTOR = 'meta[name="thomas-widget"]';
/** Where this widget's visitor credential is kept; erasing the visitor removes it. */
export const credentialStorageKey = (widgetKey: string) => STORAGE_PREFIX + widgetKey;
type Credential = Required<Pick<VisitorSessionInput, "visitorId" | "credential">>;

export interface Session {
  get(refresh?: boolean): Promise<VisitorSession>;
  dispose(): void;
}
export interface SessionOptions {
  key: string;
  parentOrigin: string;
  fetch?: typeof fetch;
  storage?: Pick<Storage, "getItem" | "setItem">;
  locale?: Locale;
  now?: () => number;
  /** Test seam; production draws a random UUID once per createSession. */
  newPageSessionId?: () => string;
}

export function readFrameMeta(
  frameDocument: Document = document,
): Pick<SessionOptions, "key" | "parentOrigin"> {
  const meta: unknown = JSON.parse(
    frameDocument.querySelector<HTMLMetaElement>(FRAME_META_SELECTOR)?.content ?? "null",
  );
  if (
    !meta ||
    typeof meta !== "object" ||
    !("key" in meta) ||
    typeof meta.key !== "string" ||
    !("parentOrigin" in meta) ||
    typeof meta.parentOrigin !== "string"
  )
    throw new WidgetError(ErrorCode.WIDGET_NOT_FOUND);
  return { key: meta.key, parentOrigin: meta.parentOrigin };
}

/** The caller supplies parentOrigin from core's escaped thomas-widget frame meta. */
export function createSession(options: SessionOptions): Session {
  const fetcher = options.fetch ?? fetch;
  const now = options.now ?? Date.now;
  const storageKey = credentialStorageKey(options.key);
  // One id per page load, never stored: core binds this page's conversations to it, so a reload (a new
  // createSession) starts blank while a token refresh in the same page keeps its chat.
  const pageSessionId = (options.newPageSessionId ?? (() => crypto.randomUUID()))();
  let storage = options.storage;
  let credential: Credential | undefined;
  let current: VisitorSession | undefined;
  let pending: Promise<VisitorSession> | undefined;
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;
  try {
    storage ??= localStorage;
    const saved: unknown = JSON.parse(storage.getItem(storageKey) ?? "null");
    if (
      saved &&
      typeof saved === "object" &&
      "visitorId" in saved &&
      typeof saved.visitorId === "string" &&
      "credential" in saved &&
      typeof saved.credential === "string"
    )
      credential = saved as Credential;
  } catch {
    storage = undefined;
  }

  async function issue(): Promise<VisitorSession> {
    const post = (saved?: Credential) =>
      fetcher(`${widgetPath(options.key)}/sessions`, {
        method: "POST",
        credentials: "omit",
        headers: requestHeaders(options.locale, { "Content-Type": "application/json" }),
        body: JSON.stringify({
          parentOrigin: options.parentOrigin,
          pageSessionId,
          ...saved,
        } satisfies VisitorSessionInput),
      });
    let response = await post(credential);
    if (response.status === HTTP_UNAUTHORIZED && credential) {
      const error = await responseError(response, options.locale);
      if (error.code !== ErrorCode.VISITOR_TOKEN_INVALID) throw error;
      credential = undefined;
      response = await post();
    }
    if (!response.ok) throw await responseError(response, options.locale);
    const next = ((await response.json()) as { data: VisitorSession }).data;
    if (!next?.token || !Number.isFinite(Date.parse(next.expiresAt)))
      throw new WidgetError(ErrorCode.INTERNAL_ERROR, options.locale);
    if (next.credential) credential = { visitorId: next.visitorId, credential: next.credential };
    if (credential) {
      try {
        storage?.setItem(storageKey, JSON.stringify(credential));
      } catch {
        storage = undefined;
      }
    }
    current = next;
    clearTimeout(refreshTimer);
    const delay = Date.parse(next.expiresAt) - now() - TOKEN_REFRESH_MARGIN_MS;
    if (!disposed && delay > 0)
      refreshTimer = setTimeout(() => {
        void get(true).catch(() => undefined);
      }, delay);
    return next;
  }
  function get(refresh = false): Promise<VisitorSession> {
    if (pending) return pending;
    if (!refresh && current && Date.parse(current.expiresAt) - now() > TOKEN_REFRESH_MARGIN_MS)
      return Promise.resolve(current);
    pending = issue().finally(() => {
      pending = undefined;
    });
    return pending;
  }
  return {
    get,
    dispose() {
      disposed = true;
      clearTimeout(refreshTimer);
    },
  };
}
