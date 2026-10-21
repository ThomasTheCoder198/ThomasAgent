"use client";

import { useLocale } from "next-intl";
import { useState } from "react";

import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { steerRun, stopRun } from "./api";
import type { ChatMessage } from "./contract";
import { stoppedRunOf } from "./run-notice";
import type { useRunState } from "./useRunRecord";

/** Stop races the run's own ending; these answers mean "already over", which is not worth a toast. */
const RUN_GONE: ReadonlySet<string> = new Set([ErrorCode.NOT_FOUND, ErrorCode.RUN_NOT_ACTIVE]);

type Options = {
  orgId: string;
  busy: boolean;
  messages: ChatMessage[];
  /** Ends the stream in the browser. */
  abort: () => Promise<void>;
  /** The id of the latest chat request, quoted when a stopped run is reported. */
  requestId: () => string | undefined;
  run: ReturnType<typeof useRunState>;
  onError: (error: unknown) => void;
};

/** Stop and Steer for the run streaming in this tab (R17, PW-2c3). */
export function useRunControls({ orgId, busy, messages, abort, requestId, run, onError }: Options) {
  const locale = useLocale() as Locale;
  const [steering, setSteering] = useState(false);
  // Both need the run id from the `start` part; before it arrives there is nothing to address (Review Focus 2).
  // Only the thread's last message can be the streaming run's: until `start` adds it, the latest assistant message
  // belongs to the previous, finished run, and addressing that one answers RUN_NOT_ACTIVE.
  const last = messages.at(-1);
  const runId = busy && last?.role === "assistant" ? last.metadata?.runId : undefined;
  const canSteer = busy && !!runId && !steering;

  async function steer(text: string) {
    if (!canSteer || !runId) return;
    setSteering(true);
    try {
      await steerRun(orgId, runId, text, locale);
    } catch (err) {
      onError(err);
    } finally {
      setSteering(false);
    }
  }

  /** Tell core first (it saves the partial answer), then drop the connection. */
  async function stop() {
    if (runId) {
      try {
        const { status } = await stopRun(orgId, runId, locale);
        run.setLastRun(stoppedRunOf(status, runId, requestId()));
      } catch (err) {
        if (!(err instanceof ApiError && RUN_GONE.has(err.code))) onError(err);
      }
    }
    void abort();
  }

  return { canSteer, steering, steer, stop };
}
