"use client";

import { useCallback, useState } from "react";

import type { PreviewTarget } from "@/features/attachments/preview";

import type { EvidenceTab } from "./evidence/EvidencePanel";

type EvidenceState = {
  open: boolean;
  tab: EvidenceTab;
  messageId: string | undefined;
  n: number | undefined;
  /** k of the `[n.k]` roundel that opened the panel (R10); picking a source or tag clears it. */
  block: number | undefined;
  /** An attachment opened from its chip: the panel shows that file instead of a citation. */
  target: PreviewTarget | undefined;
};

/** Which citation the evidence panel shows, for which message, on which tab. */
export function useEvidence(initiallyOpen: boolean) {
  const [state, setState] = useState<EvidenceState>({
    open: initiallyOpen,
    tab: "evidence",
    messageId: undefined,
    n: undefined,
    block: undefined,
    target: undefined,
  });
  const cite = useCallback(
    (messageId: string, n: number, block?: number) =>
      setState({ open: true, tab: "evidence", messageId, n, block, target: undefined }),
    [],
  );
  const view = useCallback(
    (target: PreviewTarget) =>
      setState((s) => ({ ...s, open: true, tab: "evidence", n: undefined, block: undefined, target })),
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
    (n: number) => setState((s) => ({ ...s, tab: "evidence", n, block: undefined, target: undefined })),
    [],
  );
  // A pill is ink-filled only while the open Evidence tab shows its source; closing or leaving the tab frees it.
  const selectedFor = useCallback(
    (messageId: string) =>
      state.open && state.tab === "evidence" && !state.target && state.messageId === messageId
        ? state.n
        : undefined,
    [state],
  );
  return { ...state, selectedFor, cite, view, inspect, setTab, close, selectInMessage };
}
