import { WidgetApi, requestHeaders, responseError, widgetPath } from "../client/api";
import { createChatClient } from "../client/chat-client";
import {
  createSession,
  credentialStorageKey,
  FRAME_META_SELECTOR,
  readFrameMeta,
} from "../client/session";
import { pickLocale } from "../i18n";
import { CLOSE_MESSAGE, UNREAD_MESSAGE } from "../../messages";
import type { VisitorIdentityInput, WidgetConfigPublic } from "../../types";
import { mountApp } from "./app";
import type { PreviewData } from "./app";

const IDENTIFIED_SUFFIX = ":identified";
const MOUNT_ID = "app";

function remember(key: string, value: string | null): boolean {
  try {
    if (value === null) localStorage.removeItem(key);
    else if (value) localStorage.setItem(key, value);
    return localStorage.getItem(key) !== null;
  } catch {
    return false;
  }
}

/** Boots the chat UI inside the frame document served by core; a no-op elsewhere (tests, bundles). */
export async function bootFrame(doc: Document = document): Promise<void> {
  const root = doc.getElementById(MOUNT_ID);
  if (!root || !doc.querySelector(FRAME_META_SELECTOR)) return;
  const meta = readFrameMeta(doc);
  // Until the config names the widget's language, only the browser's can be used.
  const browserLocale = pickLocale(undefined, navigator.language);
  const fetched = await fetch(`${widgetPath(meta.key)}/config`, {
    credentials: "omit",
    headers: requestHeaders(browserLocale),
  });
  if (!fetched.ok) {
    root.textContent = (await responseError(fetched, browserLocale)).message;
    return;
  }
  const config = ((await fetched.json()) as { data: WidgetConfigPublic }).data;
  const locale = pickLocale(config.locale, navigator.language);
  const session = createSession({ ...meta, locale });
  const api = new WidgetApi(meta.key, session, undefined, locale);
  const client = createChatClient(api);
  const identifiedKey = `${credentialStorageKey(meta.key)}${IDENTIFIED_SUFFIX}`;
  const visitor = await session.get();
  const optional =
    config.identityForm === "optional" && localStorage.getItem(identifiedKey) === null;
  const post = (type: string) => window.parent.postMessage({ type }, meta.parentOrigin);
  mountApp(root, {
    client,
    config,
    locale,
    needsIdentity: config.identityForm !== "off" && (visitor.requiresIdentity || optional),
    services: {
      saveIdentity: async (input: VisitorIdentityInput) => {
        await api.data("/visitor", { method: "PATCH", body: JSON.stringify(input) });
        remember(identifiedKey, "1");
      },
      eraseVisitor: async () => {
        await api.data("/visitor", { method: "DELETE" });
        remember(identifiedKey, null);
        remember(credentialStorageKey(meta.key), null);
        session.dispose();
        window.location.reload();
      },
      loadPreview: (conversationId, n) =>
        api.data<PreviewData>(
          `/conversations/${encodeURIComponent(conversationId)}/sources/${n}/preview`,
        ),
      close: () => post(CLOSE_MESSAGE),
      unread: () => post(UNREAD_MESSAGE),
    },
  });
  // Every page load starts a blank chat: no conversation list is read here, and core would answer only
  // for this page session anyway.
}
