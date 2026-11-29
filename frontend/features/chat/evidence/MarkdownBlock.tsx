"use client";

import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

const REMARK_PLUGINS = [remarkGfm];

/**
 * Parsers hand blocks over as Markdown (pipe tables, **bold**). The cited document stays light paper in both
 * themes, so every colour here is page ink, never a UI token; a wide table scrolls sideways instead of wrapping
 * its pipes. One map for every place a source block is shown (the Evidence page and the citation popover).
 */
const blockComponents = {
  p: ({ children }) => <p className="mb-2 text-pretty break-words last:mb-0">{children}</p>,
  h1: ({ children }) => <h4 className="mb-2 text-base font-semibold break-words">{children}</h4>,
  h2: ({ children }) => <h4 className="mb-2 font-semibold break-words">{children}</h4>,
  h3: ({ children }) => <h4 className="mb-1 font-semibold break-words">{children}</h4>,
  h4: ({ children }) => <h4 className="mb-1 font-semibold break-words">{children}</h4>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  ul: ({ children }) => <ul className="mb-2 ml-5 list-disc space-y-1 last:mb-0">{children}</ul>,
  ol: ({ children }) => <ol className="mb-2 ml-5 list-decimal space-y-1 last:mb-0">{children}</ol>,
  a: ({ children }) => <span className="underline underline-offset-2">{children}</span>,
  code: ({ children }) => <code className="tabular text-xs break-words">{children}</code>,
  table: ({ children }) => (
    <div className="border-page-ink/20 mb-2 max-w-full overflow-x-auto rounded-sm border last:mb-0">
      <table className="w-full border-collapse text-xs">{children}</table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border-page-ink/20 bg-page-ink/5 border-b px-2 py-1.5 text-left font-semibold whitespace-nowrap">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border-page-ink/10 min-w-24 border-b px-2 py-1.5 align-top [tr:last-child_&]:border-b-0">
      {children}
    </td>
  ),
} as Components;

/** A source block's Markdown as page-ink prose; the caller sets the surface, width and any clamping. */
export function MarkdownBlock({ text }: { text: string }) {
  return (
    <ReactMarkdown remarkPlugins={REMARK_PLUGINS} components={blockComponents}>
      {text}
    </ReactMarkdown>
  );
}
