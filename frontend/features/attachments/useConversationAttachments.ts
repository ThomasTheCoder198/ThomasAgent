"use client";

import { useLocale } from "next-intl";
import { useCallback, useEffect, useState } from "react";

import type { Locale } from "@/i18n/config";

import { listAttachments } from "./api";
import type { ChatAttachment } from "./contract";

/**
 * What a sent chip shows: the record (ready, failed…), `expired` when the list was read and the file is not in it
 * (purged after 30 days, or deleted), `unknown` when the list could not be read (never claim expired then), and
 * `loading` while it is on its way.
 */
export type SentAttachmentStatus = ChatAttachment | "expired" | "unknown" | "loading";

type Load = { state: "loading" | "failed" | "done"; records: ReadonlyMap<string, ChatAttachment> };

const EMPTY: ReadonlyMap<string, ChatAttachment> = new Map();

/**
 * The conversation's attachments, read once with a stored conversation (one page holds them all; amendment #5).
 * Files sent from this tab after the read are `remember`ed, so they never read as expired. A new chat has none
 * stored and makes no request.
 */
export function useConversationAttachments(orgId: string, conversationId: string, stored: boolean) {
  const locale = useLocale() as Locale;
  const [load, setLoad] = useState<Load>(() => ({ state: stored ? "loading" : "done", records: EMPTY }));
  const [sent, setSent] = useState<ReadonlyMap<string, ChatAttachment>>(EMPTY);

  useEffect(() => {
    if (!stored) return;
    const controller = new AbortController();
    listAttachments({ orgId, conversationId }, locale, controller.signal).then(
      (records) => setLoad({ state: "done", records: new Map(records.map((r) => [r.id, r])) }),
      () => {
        if (!controller.signal.aborted) setLoad({ state: "failed", records: EMPTY });
      },
    );
    return () => controller.abort();
  }, [orgId, conversationId, stored, locale]);

  const remember = useCallback((records: readonly ChatAttachment[]) => {
    if (records.length === 0) return;
    setSent((current) => new Map([...current, ...records.map((r) => [r.id, r] as const)]));
  }, []);

  function statusOf(id: string): SentAttachmentStatus {
    const record = sent.get(id) ?? load.records.get(id);
    if (record) return record.status === "expired" ? "expired" : record;
    if (load.state === "loading") return "loading";
    return load.state === "failed" ? "unknown" : "expired";
  }

  const live = [...load.records.values()].filter((r) => r.status !== "expired" && !sent.has(r.id)).length;
  return { statusOf, remember, count: live + sent.size };
}

export type ConversationAttachments = ReturnType<typeof useConversationAttachments>;
