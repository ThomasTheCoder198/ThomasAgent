"use client";

import { useEffect, useState, type RefObject } from "react";

import type { ChatClient } from "../../../../widget/src/frame/client/chat-client";
import type { FrameServices, PreviewData } from "../../../../widget/src/frame/ui/app";
import type { WidgetConfigPublic } from "../../../../widget/src/types";
import { locatorOf } from "./preview";
import { loadPreview } from "@/features/chat/evidence/preview";
import type { Locale } from "@/i18n/config";

import type { PreviewBundle } from "./previewBundle";

const THEME_ATTRIBUTE = "data-theme";
const DARK = "dark";

type Hooks = {
  /** The conversation as the operator stream delivered it, with the file ids the visitor projection hides. */
  client: ChatClient;
  orgId: string;
  onClose: () => void;
  onNewChat: () => void;
};

/** True while the console is in its dark theme (next-themes writes the resolved theme on <html>). */
function useConsoleDark(): boolean {
  const [dark, setDark] = useState(false);
  useEffect(() => {
    const root = document.documentElement;
    const read = () => setDark(root.getAttribute(THEME_ATTRIBUTE) === DARK);
    read();
    const observer = new MutationObserver(read);
    observer.observe(root, { attributes: true, attributeFilter: [THEME_ATTRIBUTE] });
    return () => observer.disconnect();
  }, []);
  return dark;
}

function sourceOf(client: ChatClient, n: number): Record<string, unknown> | undefined {
  return client.state.messages
    .flatMap((message) => message.parts)
    .map(locatorOf)
    .find((locator) => locator?.n === n);
}

function previewServices(
  config: WidgetConfigPublic,
  { client, orgId, onClose, onNewChat }: Hooks,
): FrameServices {
  return {
    // A preview has no visitor: nothing is stored and nothing is erased.
    saveIdentity: async () => {},
    eraseVisitor: async () => onNewChat(),
    loadPreview: async (conversationId, n): Promise<PreviewData> => {
      const { kbId, fileId, fileVersion } = sourceOf(client, n) ?? {};
      if (typeof kbId !== "string" || typeof fileId !== "string" || !conversationId)
        throw Object.assign(new Error("source unavailable"), { code: "NOT_FOUND" });
      const version = typeof fileVersion === "number" ? fileVersion : undefined;
      const { blocks } = await loadPreview(orgId, kbId, fileId, version, config.locale as Locale);
      return { blocks: blocks.map(({ blockId, text }) => ({ blockId, text })) };
    },
    close: onClose,
    unread: () => {},
  };
}

/**
 * Draws the real widget frame UI in a shadow root, so its stylesheet cannot touch the console and the console's cannot
 * touch it. The frame reads its config once, so a draft edit remounts it into a fresh stage; the chat client outlives
 * the remount, which keeps the conversation.
 */
export function usePreviewFrame(
  host: RefObject<HTMLElement | null>,
  active: boolean,
  bundle: PreviewBundle | undefined,
  config: WidgetConfigPublic,
  chat: { api: { newConversation(): void }; client: ChatClient; shown: ChatClient } | undefined,
  orgId: string,
  onClose: () => void,
): void {
  const dark = useConsoleDark();
  // The parent rebuilds `config` on every keystroke; the frame only needs to remount when its content changes.
  const configKey = JSON.stringify(config);

  useEffect(() => {
    const element = host.current;
    if (!active || !element || !bundle || !chat) return;
    const { api, client, shown } = chat;
    const app = bundle.mount(
      element,
      {
        client: shown,
        config: JSON.parse(configKey) as WidgetConfigPublic,
        locale: config.locale as Locale,
        needsIdentity: config.identityForm !== "off",
        services: previewServices(config, { client, orgId, onClose, onNewChat: () => api.newConversation() }),
      },
      dark,
    );
    return () => app.dispose();
    // `config` is compared by value through configKey.
  }, [active, bundle, dark, configKey, chat, orgId, onClose, host]); // eslint-disable-line react-hooks/exhaustive-deps
}
