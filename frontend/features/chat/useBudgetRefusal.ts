"use client";

import { useLocale } from "next-intl";
import { useEffect, useState } from "react";

import { budgetRefusalOf } from "@/features/budget/refusal";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { fetchConversation } from "./api";
import type { ChatMessage } from "./contract";
import { isAttachmentRefusal } from "./send-refusal";
import type { useRunState } from "./useRunRecord";

/** Core answers one of these for a conversation it never stored: the refused send was a new chat's first. */
const NEVER_STORED: ReadonlySet<string> = new Set([ErrorCode.NOT_FOUND, ErrorCode.CONVERSATION_NOT_FOUND]);

type Options = {
  orgId: string;
  chatId: string;
  run: ReturnType<typeof useRunState>;
  setMessages: (messages: ChatMessage[]) => void;
};

/**
 * D1: a send over the daily cap is refused before core stores anything, so nothing the tab drew for it is real.
 * This hook keeps what the user typed, puts the thread (and, for a new chat, the address bar) back to what core
 * holds, and exposes the refusal for the notice above the composer. Raising the cap clears it and the draft stays.
 * A send refused for its attachments (M5, `ATTACHMENT_NOT_READY`…) is rolled back the same way; `refusal` tells the
 * composer to restore the draft and the chips.
 */
export function useBudgetRefusal({ orgId, chatId, run, setMessages }: Options) {
  const locale = useLocale() as Locale;
  const [sent, setSent] = useState({ text: "", from: "" });
  const error = run.streamError;
  const refusal = budgetRefusalOf(error);
  const refused = refusal || isAttachmentRefusal(error) ? error : undefined;

  useEffect(() => {
    if (!refused) return;
    let current = true;
    fetchConversation(orgId, chatId, locale).then(
      (detail) => current && setMessages(detail.messages),
      (failure: unknown) => {
        if (!current || !(failure instanceof ApiError) || !NEVER_STORED.has(failure.code)) return;
        setMessages([]);
        window.history.replaceState(null, "", sent.from);
      },
    );
    return () => {
      current = false;
    };
  }, [refused, sent.from, orgId, chatId, locale, setMessages]);

  return {
    /** Call before every send or retry: `text` is what the composer gives back after a refusal ("" for a retry). */
    remember: (text: string) =>
      setSent({ text, from: `${window.location.pathname}${window.location.search}` }),
    /** Set while the last send was refused before core stored it: the composer takes `text` (and its chips) back. */
    refusal: refused ? { key: refused, code: refused.code, text: sent.text } : undefined,
    budget:
      refusal && refused
        ? {
            details: refusal,
            orgId,
            draft: { key: refused, text: sent.text },
            onRaised: () => run.setStreamError(undefined),
          }
        : undefined,
  };
}
