"use client";

import { useCallback, useState } from "react";

import type { EvidenceTab } from "./evidence/EvidencePanel";

type EvidenceState = {
  open: boolean;
  tab: EvidenceTab;
  messageId: string | undefined;
  n: number | undefined;
  /** k of the `[n.k]` roundel that opened the panel (R10); picking a source or tag clears it. */
  block: number | undefined;
};

/** Which citation the evidence panel shows, for which message, on which tab. */
export function useEvidence(initiallyOpen: boolean) {
  const [state, setState] = useState<EvidenceState>({
    open: initiallyOpen,
    tab: "evidence",
    messageId: undefined,
    n: undefined,
    block: undefined,
  });
  const cite = useCallback(
    (messageId: string, n: number, block?: number) =>
      setState({ open: true, tab: "evidence", messageId, n, block }),
    [],
  );
  const inspect = useCallback(
    (messageId?: string) =>
      setState((s) => ({ ...s, open: true, tab: "inspector", messageId: messageId ?? s.messageId })),
    [],
  );
  const setTab = useCallback((tab: EvidenceTab) => setState((s) => ({ ...s, tab })), []);
  const close = useCallback(() => setState((s) => ({ ...s, open: false })), []);
  const selectInMessage = useCallback(
    (n: number) => setState((s) => ({ ...s, tab: "evidence", n, block: undefined })),
    [],
  );
  // A pill is ink-filled only while the open Evidence tab shows its source; closing or leaving the tab frees it.
  const selectedFor = useCallback(
    (messageId: string) =>
      state.open && state.tab === "evidence" && state.messageId === messageId ? state.n : undefined,
    [state],
  );
  return { ...state, selectedFor, cite, inspect, setTab, close, selectInMessage };
}
