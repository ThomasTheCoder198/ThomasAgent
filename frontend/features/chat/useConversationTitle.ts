"use client";

import { useLocale } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { isToolLine } from "@/components/lines";
import { announceRecent } from "@/features/shell/recents";
import type { Locale } from "@/i18n/config";

import { fetchRecents } from "./api";
import type { ChatMessage } from "./contract";

type Options = {
  orgId: string;
  chatId: string;
  /** The title the page was drawn with. */
  initialTitle: string;
  /** The chat had no messages when the page opened: its title is written by its first run. */
  isNew: boolean;
  busy: boolean;
  /** `ready` only: an `error` end may mean core never stored the conversation. */
  ready: boolean;
  messages: ChatMessage[];
};

/**
 * Core names a new conversation inside its first run and stores the title before the stream ends (R13), but the
 * header and the sidebar's Recent list were drawn before that. When the first stream ends cleanly, one read of the
 * conversation list gives the stored title; the header shows it and Recent is told (`announceRecent`). Nothing
 * re-renders the route, so a run or a decision still going in this tab is untouched, and nothing polls. It waits for an
 * assistant message: core's `start` creates it once the conversation is stored. A failed read leaves "New chat"
 * until the next navigation, which draws the stored title.
 */
export function useConversationTitle({
  orgId,
  chatId,
  initialTitle,
  isNew,
  busy,
  ready,
  messages,
}: Options): string {
  const locale = useLocale() as Locale;
  const [title, setTitle] = useState(initialTitle);
  const asked = useRef(false);
  const accepted = messages.some((m) => m.role === "assistant");
  useEffect(() => {
    if (!isNew || asked.current || busy || !ready || !accepted) return;
    asked.current = true;
    void fetchRecents(orgId, locale)
      .then((list) => {
        const stored = list.find((c) => c.id === chatId);
        if (!stored?.title.trim()) return;
        setTitle(stored.title);
        announceRecent({ id: chatId, title: stored.title, lines: stored.lines.filter(isToolLine) });
      })
      .catch(() => undefined);
  }, [isNew, busy, ready, accepted, orgId, chatId, locale]);
  return title;
}
