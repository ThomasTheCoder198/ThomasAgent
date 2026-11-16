"use client";

import { createContext, memo, useContext } from "react";

import type { Citation } from "../run-view";
import { Answer } from "./Answer";

export type NarrationEvidence = {
  citations: readonly Citation[];
  flagged: ReadonlySet<number>;
  selected?: number;
  onCite: (n: number, block?: number) => void;
};

/** What the turn's answer cites, handed to the trail by context so `RunLine` does not thread it through every row. */
export const NarrationEvidenceContext = createContext<NarrationEvidence>({
  citations: [],
  flagged: new Set(),
  onCite: () => undefined,
});

/** The step's voice is the thought steps': small and muted. */
const NARRATION_TONE = "text-muted-foreground min-w-0 pt-0.5 text-sm leading-relaxed break-words";

/**
 * What the model said between tool rounds, drawn by the same Markdown pipeline as the answer, so a marker that does
 * appear in it still becomes a pill and a table or a code block still scrolls inside its own box.
 */
export const NarrationNote = memo(function NarrationNote({ text }: { text: string }) {
  const evidence = useContext(NarrationEvidenceContext);
  return <Answer text={text} streaming={false} className={NARRATION_TONE} {...evidence} />;
});
