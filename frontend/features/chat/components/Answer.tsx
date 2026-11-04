"use client";

import { useTranslations } from "next-intl";
import { createContext, memo, useContext, useMemo } from "react";
import ReactMarkdown, { type Components, type Options } from "react-markdown";
import remarkGfm from "remark-gfm";

import { normalizeCitations } from "../citation-normalize";
import { useSmoothText } from "../hooks/useSmoothText";
import { CITE_TAG, remarkCitations } from "../remark-citations";
import { CitationRoundel } from "./CitationRoundel";
import { Caret } from "./StationContent";

type Props = {
  text: string;
  streaming: boolean;
  citationNumbers: readonly number[];
  /** Citation numbers the check flagged. */
  flagged: ReadonlySet<number>;
  selected?: number;
  /** `block` is the k of an `[n.k]` marker (R10); absent for a plain `[n]`. */
  onCite: (n: number, block?: number) => void;
};

type CiteState = {
  selected?: number;
  flagged: ReadonlySet<number>;
  onCite: (n: number, block?: number) => void;
};

/**
 * Selection travels by context so the Markdown `components` map below stays a module constant: a map
 * rebuilt per render would give React a new component type on every streamed delta and remount each roundel.
 */
const CiteContext = createContext<CiteState>({ flagged: new Set(), onCite: () => undefined });

function CiteRef({ n, block }: { n: string | number; block?: string | number }) {
  const t = useTranslations("chat");
  const { selected, flagged, onCite } = useContext(CiteContext);
  const value = Number(n);
  const blockNumber = block === undefined ? undefined : Number(block);
  return (
    <CitationRoundel
      n={value}
      label={t("citation", { n: value })}
      selected={selected === value}
      flagged={flagged.has(value)}
      flagLabel={t("citationFlagged")}
      onSelect={(picked) => onCite(picked, blockNumber)}
      size="inline"
      className="animate-pop top-px align-super"
    />
  );
}

const components = {
  p: ({ children }) => <p className="mb-4 max-w-[70ch] text-pretty last:mb-0">{children}</p>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  h3: ({ children }) => <h3 className="mt-6 mb-2 text-lg leading-snug font-semibold">{children}</h3>,
  ul: ({ children }) => <ul className="mb-4 ml-6 max-w-[70ch] list-disc space-y-1">{children}</ul>,
  ol: ({ children }) => <ol className="mb-4 ml-6 max-w-[70ch] list-decimal space-y-1">{children}</ol>,
  a: ({ children, href }) => (
    <a href={href} target="_blank" rel="noreferrer" className="text-primary underline">
      {children}
    </a>
  ),
  table: ({ children }) => (
    <div className="border-border bg-card animate-fade my-4 overflow-x-auto rounded-sm border">
      <table className="w-full border-collapse text-sm">{children}</table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border-border bg-muted text-foreground border-b px-3 py-2 text-left text-[0.8125rem] font-semibold">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border-border border-b px-3 py-2 align-top first:w-[30%] first:font-semibold [tr:last-child_&]:border-b-0">
      {children}
    </td>
  ),
  [CITE_TAG]: CiteRef,
} as Components;

/** The answer as Markdown, its `[n]` markers drawn as roundels that open the cited block. */
export const Answer = memo(function Answer({
  text,
  streaming,
  citationNumbers,
  flagged,
  selected,
  onCite,
}: Props) {
  const known = useMemo(() => new Set(citationNumbers), [citationNumbers]);
  const plugins = useMemo<Options["remarkPlugins"]>(() => [remarkGfm, [remarkCitations, { known }]], [known]);
  const revealed = useSmoothText(text, streaming);
  const body = useMemo(() => normalizeCitations(revealed, known), [revealed, known]);
  const cite = useMemo(() => ({ selected, flagged, onCite }), [selected, flagged, onCite]);
  return (
    <CiteContext.Provider value={cite}>
      <div className="animate-fade text-base leading-[1.7]">
        <ReactMarkdown remarkPlugins={plugins} components={components}>
          {body}
        </ReactMarkdown>
        {(streaming || revealed.length < text.length) && <Caret />}
      </div>
    </CiteContext.Provider>
  );
});
