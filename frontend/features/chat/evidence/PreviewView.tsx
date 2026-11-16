"use client";

import { useTranslations } from "next-intl";
import { useEffect, useRef } from "react";

import { cn } from "@/lib/cn";
import type { FilePreview, PreviewBlock } from "@/lib/ragx/types";

import { citedSource } from "../citation-source";
import { CitationPill } from "../components/CitationPill";
import type { Citation } from "../run-view";
import { MarkdownBlock } from "./MarkdownBlock";

type Props = {
  preview: FilePreview;
  citations: Citation[];
  selected: number | undefined;
  /** k of an `[n.k]` citation (R10): the 1-based position in the source's block list; anything unusable means every block. */
  selectedBlock?: number | undefined;
  onSelect: (n: number) => void;
};

const PREFORMATTED = new Set<PreviewBlock["type"]>(["code", "formula"]);
/**
 * blockIds keep ragx's label order, so [n.k] is entry k-1; a k that points nowhere keeps the whole source lit.
 */
function blocksToHighlight(picked: Citation | undefined, k: number | undefined) {
  const ids = picked?.locator?.blockIds ?? [];
  const one = k !== undefined && Number.isInteger(k) ? ids[k - 1] : undefined;
  return { selectedBlocks: new Set(one === undefined ? ids : [one]), exact: one !== undefined };
}

/** Render the source in block order; page images with bbox overlays wait for M5. */
export function PreviewView({ preview, citations, selected, selectedBlock, onSelect }: Props) {
  const t = useTranslations("evidence");
  const firstHit = useRef<HTMLDivElement>(null);
  // A version mismatch can preserve positional ids but change their content, so it never highlights.
  const sameVersion = (c: Citation) =>
    c.locator?.fileVersion === undefined || c.locator.fileVersion === preview.version;
  const current = citations.filter(sameVersion);
  const picked = citations.find((c) => c.n === selected);
  const { selectedBlocks, exact } = blocksToHighlight(
    picked && sameVersion(picked) ? picked : undefined,
    selectedBlock,
  );
  const present = new Set(preview.blocks.map((b) => b.blockId));
  const staleVersion = picked !== undefined && !sameVersion(picked);
  const changed =
    staleVersion || (selectedBlocks.size > 0 && ![...selectedBlocks].some((id) => present.has(id)));
  const firstHitId = preview.blocks.find((block) => selectedBlocks.has(block.blockId))?.blockId;

  useEffect(() => {
    firstHit.current?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, [selected, selectedBlock, preview.fileId]);

  return (
    <div className="bg-page text-page-ink shadow-page text-caption relative min-w-0 rounded-sm px-4 pt-4 pb-6 leading-relaxed @lg:px-6 @lg:pt-6 @lg:pb-8">
      {changed && <p className="text-muted-foreground text-caption mb-4">{t("changed")}</p>}
      {preview.blocks.map((block) => {
        const tags = current.filter((c) => c.locator?.blockIds.includes(block.blockId));
        const hit = selectedBlocks.has(block.blockId);
        return (
          <div
            key={block.blockId}
            ref={hit && firstHitId === block.blockId ? firstHit : undefined}
            data-hit={hit}
            aria-current={exact && hit ? "true" : undefined}
            className={cn(
              "outline-kb relative mb-2 rounded-sm transition-[background-color,outline-color] duration-300",
              hit && "bg-page-hit animate-hit outline-2",
            )}
          >
            {tags.length > 0 && (
              // In the flow above the block, not in a gutter: a pill is as wide as its text, so no margin fits it.
              <span className="mb-1 flex flex-wrap gap-1">
                {tags.map((c) => (
                  <CitationPill
                    key={c.n}
                    variant="compact"
                    source={citedSource(c)}
                    selected={c.n === selected}
                    onSelect={onSelect}
                  />
                ))}
              </span>
            )}
            <BlockText block={block} />
          </div>
        );
      })}
    </div>
  );
}

function BlockText({ block }: { block: PreviewBlock }) {
  if (block.type === "heading") return <h3 className="mt-1 mb-2 font-semibold">{block.text}</h3>;
  if (PREFORMATTED.has(block.type))
    return <pre className="tabular overflow-x-auto text-xs whitespace-pre-wrap">{block.text}</pre>;
  if (block.type === "caption") return <p className="text-xs italic opacity-80">{block.text}</p>;
  return <MarkdownBlock text={block.text} />;
}
