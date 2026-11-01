"use client";

import { useLocale } from "next-intl";
import { useCallback, useEffect, useState } from "react";

import type { Locale } from "@/i18n/config";
import type { ApiError } from "@/lib/api/client";
import type { RunSummary } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { fetchConversation } from "./api";
import { STALE_APPROVAL_CODES } from "./approvals";
import { RUNNING_POLL_INTERVAL_MS, type ChatMessage } from "./contract";

/** What this tab knows about how the thread's latest run ended: core's `lastRun` and the stream failure it saw. */
export function useRunState(initialRun: RunSummary | null) {
  const [lastRun, setLastRun] = useState<RunSummary | null>(initialRun);
  const [streamError, setStreamError] = useState<ApiError | undefined>(undefined);
  return { lastRun, setLastRun, streamError, setStreamError };
}

type Run = ReturnType<typeof useRunState>;

type SyncOptions = {
  orgId: string;
  chatId: string;
  busy: boolean;
  run: Run;
  setMessages: (messages: ChatMessage[]) => void;
};

/**
 * Keeps the thread equal to what core stored (PW-2c3): a run still going in another tab or after a reload is read
 * again until it ends, and a stream that broke (`RUN_STREAM_INCOMPLETE`) is replaced by the saved answer.
 */
export function useRunSync({ orgId, chatId, busy, run, setMessages }: SyncOptions) {
  const locale = useLocale() as Locale;
  const { lastRun, streamError, setLastRun, setStreamError } = run;
  /** True when the conversation was read; a failed read leaves what is on screen and says so. */
  const refetch = useCallback(
    async (current: () => boolean = () => true) => {
      try {
        const detail = await fetchConversation(orgId, chatId, locale);
        if (!current()) return false;
        setLastRun(detail.lastRun);
        if (detail.lastRun?.status === "running") return true;
        setMessages(detail.messages);
        if (detail.lastRun?.status === "completed") setStreamError(undefined);
        return true;
      } catch {
        // The next tick or the user's retry tries again.
        return false;
      }
    },
    [orgId, chatId, locale, setLastRun, setStreamError, setMessages],
  );

  const elsewhere = lastRun?.status === "running" && !busy;
  useEffect(() => {
    if (!elsewhere) return;
    const timer = setInterval(() => void refetch(), RUNNING_POLL_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [elsewhere, refetch]);

  const incomplete = streamError?.code === ErrorCode.RUN_STREAM_INCOMPLETE;
  useEffect(() => {
    if (incomplete) void refetch();
  }, [incomplete, refetch]);

  // A decision core refused as closed or unknown (answered in another tab, expired, replaced): the toast already said
  // so, and the sign is replaced by what core stored. Nothing is left to retry, so the failure notice goes too, but
  // only once the stored state was read: after a failed read the notice and its retry are all the thread has.
  const staleApproval = streamError !== undefined && STALE_APPROVAL_CODES.has(streamError.code);
  useEffect(() => {
    if (!staleApproval) return;
    let current = true;
    void refetch(() => current).then((read) => current && read && setStreamError(undefined));
    // Starting another turn invalidates this recovery read, even when its HTTP response arrives later.
    return () => {
      current = false;
    };
  }, [staleApproval, refetch, setStreamError]);
}
