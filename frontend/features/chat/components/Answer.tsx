"use client";

import { createContext, memo, useContext, useMemo } from "react";
import ReactMarkdown, { type Components, type Options } from "react-markdown";
import remarkGfm from "remark-gfm";

import { normalizeCitations } from "../citation-normalize";
import { useSmoothText } from "../hooks/useSmoothText";
import { CITE_TAG, remarkCitations } from "../remark-citations";
import { citedSource, type CitedSource } from "../citation-source";
import type { Citation } from "../run-view";
import { CitationPill } from "./CitationPill";
import { CodeBlock, codeOfPre, InlineCode, type CodeNode } from "./CodeBlock";
import { Caret } from "./StationContent";

type Props = {
  text: string;
  streaming: boolean;
  citations: readonly Citation[];
  /** Citation numbers the check flagged. */
  flagged: ReadonlySet<number>;
  selected?: number;
  /** `block` is the k of an `[n.k]` marker (R10); absent for a plain `[n]`. */
  onCite: (n: number, block?: number) => void;
  /** Replaces the answer's type scale; the narration step passes its muted small one. */
  className?: string;
};

type CiteState = {
  sources: ReadonlyMap<number, CitedSource>;
  selected?: number;
  flagged: ReadonlySet<number>;
  onCite: (n: number, block?: number) => void;
};

/**
 * Selection travels by context so the Markdown `components` map below stays a module constant: a map
 * rebuilt per render would give React a new component type on every streamed delta and remount each roundel.
 */
const CiteContext = createContext<CiteState>({
  sources: new Map(),
  flagged: new Set(),
  onCite: () => undefined,
});

/** `more` lists the markers of the same section the pill collapsed (e.g. "1.2,3"); the first one is `n`/`block`. */
function CiteRef({ n, block, more }: { n: string | number; block?: string | number; more?: string }) {
  const { sources, selected, flagged, onCite } = useContext(CiteContext);
  const first = Number(n);
  const source = sources.get(first);
  if (!source) return null;
  const others = more ? more.split(",").map((token) => Number.parseInt(token, 10)) : [];
  const numbers = [first, ...others];
  return (
    <CitationPill
      source={source}
      block={block === undefined ? undefined : Number(block)}
      count={numbers.length}
      selected={numbers.some((c) => c === selected)}
      flagged={numbers.some((c) => flagged.has(c))}
      onSelect={onCite}
      className="animate-pop ml-1"
    />
  );
}

const components = {
  p: ({ children }) => <p className="max-w-copy mb-4 text-pretty last:mb-0">{children}</p>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  h3: ({ children }) => <h3 className="mt-6 mb-2 text-lg leading-snug font-semibold">{children}</h3>,
  ul: ({ children }) => <ul className="max-w-copy mb-4 ml-6 list-disc space-y-1">{children}</ul>,
  ol: ({ children }) => <ol className="max-w-copy mb-4 ml-6 list-decimal space-y-1">{children}</ol>,
  // A fence arrives as <pre><code>; `pre` draws the whole block from the tree, so the `code` below only ever sees inline code.
  pre: ({ node }) => {
    const { code, language } = codeOfPre(node as CodeNode | undefined);
    return <CodeBlock code={code} language={language} />;
  },
  code: ({ children }) => <InlineCode>{children}</InlineCode>,
  a: ({ children, href }) => (
    <a href={href} target="_blank" rel="noreferrer" className="text-link font-medium">
      {children}
    </a>
  ),
  table: ({ children }) => (
    <div className="border-border bg-card animate-fade my-4 overflow-x-auto rounded-sm border">
      <table className="w-full border-collapse text-sm">{children}</table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border-divider bg-muted text-foreground text-caption border-b px-3 py-2 text-left font-semibold">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border-divider border-b px-3 py-2 align-top first:w-[30%] first:font-semibold [tr:last-child_&]:border-b-0">
      {children}
    </td>
  ),
  [CITE_TAG]: CiteRef,
} as Components;

/** The answer as Markdown, its `[n]` markers drawn as bracket text that open the cited block. */
export const Answer = memo(function Answer({
  text,
  streaming,
  citations,
  flagged,
  selected,
  onCite,
  className = "leading-answer text-base",
}: Props) {
  const sources = useMemo(() => new Map(citations.map((c) => [c.n, citedSource(c)])), [citations]);
  const known = useMemo(() => new Set(sources.keys()), [sources]);
  const plugins = useMemo<Options["remarkPlugins"]>(
    () => [remarkGfm, [remarkCitations, { known, sectionOf: (n: number) => sources.get(n)?.section }]],
    [known, sources],
  );
  const revealed = useSmoothText(text, streaming);
  const body = useMemo(() => normalizeCitations(revealed, known), [revealed, known]);
  const cite = useMemo(() => ({ sources, selected, flagged, onCite }), [sources, selected, flagged, onCite]);
  return (
    <CiteContext.Provider value={cite}>
      <div className={`animate-fade ${className}`}>
        <ReactMarkdown remarkPlugins={plugins} components={components}>
          {body}
        </ReactMarkdown>
        {(streaming || revealed.length < text.length) && <Caret />}
      </div>
    </CiteContext.Provider>
  );
});
