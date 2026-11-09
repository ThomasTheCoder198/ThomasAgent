import { WidgetApi, requestHeaders, responseError, widgetPath } from "../client/api";
import { createChatClient } from "../client/chat-client";
import { createSession, readFrameMeta } from "../client/session";
import { pickLocale } from "../i18n";
import type { VisitorIdentityInput, WidgetConfigPublic, WidgetConversation } from "../../types";
import { mountApp } from "./app";
import type { PreviewData } from "./app";

const CLOSE_MESSAGE = "thomas-widget:close";
const UNREAD_MESSAGE = "thomas-widget:unread";
const STORAGE_PREFIX = "thomas-widget:";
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
  if (!root || !doc.querySelector('meta[name="thomas-widget"]')) return;
  const meta = readFrameMeta(doc);
  const fetched = await fetch(`${widgetPath(meta.key)}/config`, {
    credentials: "omit",
    headers: requestHeaders(pickLocale(undefined, navigator.language)),
  });
  if (!fetched.ok) {
    root.textContent = (
      await responseError(fetched, pickLocale(undefined, navigator.language))
    ).message;
    return;
  }
  const config = ((await fetched.json()) as { data: WidgetConfigPublic }).data;
  const locale = pickLocale(config.locale, navigator.language);
  const session = createSession({ ...meta, locale });
  const api = new WidgetApi(meta.key, session, undefined, locale);
  const client = createChatClient(api);
  const identifiedKey = `${STORAGE_PREFIX}${meta.key}${IDENTIFIED_SUFFIX}`;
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
        remember(`${STORAGE_PREFIX}${meta.key}`, null);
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
  // Resume the newest stored conversation; a failure here must not block a fresh chat.
  try {
    const newest = (await api.page<WidgetConversation[]>("/conversations")).data[0];
    if (newest) await client.load(newest.id);
  } catch {
    /* the empty greeting state is a valid start */
  }
}
