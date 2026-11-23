"use client";

import { useContext } from "react";
import { useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";
import { cn } from "@/lib/cn";
import { ChatOrgContext } from "../ChatOrgContext";
import type { CitedSource } from "../citation-source";
import { MarkdownBlock } from "../evidence/MarkdownBlock";
import { useFilePreview } from "../evidence/useFilePreview";

const HIT_STYLE = "bg-page-hit text-page-ink rounded-sm";
/** A popover is small: the passage scrolls inside a bounded box and a wide table scrolls sideways, never the page. */
const PASSAGE_BOX = "scroll-quiet max-h-56 min-w-0 max-w-full overflow-y-auto leading-relaxed";

function Fallback() {
  const t = useTranslations("chat");
  return <p className="text-muted-foreground">{t("citationPassageInEvidence")}</p>;
}

/** An attachment has no KB preview to fall back on: without stored text there is no passage to show. */
function NoAttachmentPassage() {
  const t = useTranslations("attachments.evidence");
  return <p className="text-muted-foreground">{t("passageUnavailable")}</p>;
}

function LoadedPassage({
  orgId,
  locator,
  block,
}: {
  orgId: string;
  locator: NonNullable<CitedSource["locator"]>;
  block?: number;
}) {
  const state = useFilePreview(orgId, locator.kbId, locator.fileId, locator.fileVersion);
  if (state.status === "loading")
    return (
      <div aria-busy="true" className="space-y-2">
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-4 w-2/3" />
      </div>
    );
  if (state.status === "error") return <Fallback />;
  if (locator.fileVersion !== undefined && locator.fileVersion !== state.preview.version) return <Fallback />;
  const exact = block !== undefined && Number.isInteger(block) ? locator.blockIds[block - 1] : undefined;
  const ids = new Set(exact === undefined ? locator.blockIds : [exact]);
  const hits = state.preview.blocks.filter((item) => ids.has(item.blockId) && item.text.trim());
  if (!hits.length) return <Fallback />;
  return <PassageText blocks={hits} />;
}

type PassageBlock = { blockId: string; text: string };
function storedBlocks(source: CitedSource, block: number | undefined) {
  const exact =
    block !== undefined && Number.isInteger(block) ? source.locator?.blockIds[block - 1] : undefined;
  return (source.blocks ?? []).filter(
    (item) => (exact === undefined || item.blockId === exact) && item.text.trim(),
  );
}
/** The cited text is Markdown (a table block arrives as pipes), so each block is drawn as page-ink prose on the hit highlight. */
function PassageText({ blocks }: { blocks: PassageBlock[] }) {
  return (
    <div className={PASSAGE_BOX}>
      {blocks.map((item) => (
        <Highlighted key={item.blockId} text={item.text} />
      ))}
    </div>
  );
}

function Highlighted({ text }: { text: string }) {
  // A `mark` that holds block content: it keeps the semantics of a highlighted passage and needs `block` to wrap it.
  return (
    <mark className={cn(HIT_STYLE, "mb-1 block px-1 last:mb-0")}>
      <MarkdownBlock text={text} />
    </mark>
  );
}

/** Mounted only inside an opened card/sheet; Evidence shares the versioned preview promise. */
export function CitationPassage({ source, block }: { source: CitedSource; block?: number }) {
  const orgId = useContext(ChatOrgContext);
  const blocks = storedBlocks(source, block);
  if (blocks.length) return <PassageText blocks={blocks} />;
  if (source.snippet?.trim())
    return (
      <div className={PASSAGE_BOX}>
        <Highlighted text={source.snippet} />
      </div>
    );
  if (source.locator?.attachmentId) return <NoAttachmentPassage />;
  if (!orgId || !source.locator) return <Fallback />;
  return (
    <LoadedPassage
      key={`${orgId}/${source.locator.fileId}@${source.locator.fileVersion ?? ""}`}
      orgId={orgId}
      locator={source.locator}
      block={block}
    />
  );
}
