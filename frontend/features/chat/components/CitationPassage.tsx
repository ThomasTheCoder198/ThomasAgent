"use client";

import { useContext } from "react";
import { useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";
import { ChatOrgContext } from "../ChatOrgContext";
import type { CitedSource } from "../citation-source";
import { useFilePreview } from "../evidence/useFilePreview";

const HIT_STYLE = "bg-page-hit text-page-ink rounded-sm";

function Fallback() {
  const t = useTranslations("chat");
  return <p className="text-muted-foreground">{t("citationPassageInEvidence")}</p>;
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
function PassageText({ blocks }: { blocks: PassageBlock[] }) {
  return (
    <p className="line-clamp-4 leading-relaxed">
      {blocks.map((item, index) => (
        <span key={item.blockId}>
          {index > 0 && " "}
          <mark className={HIT_STYLE}>{item.text}</mark>
        </span>
      ))}
    </p>
  );
}

/** Mounted only inside an opened card/sheet; Evidence shares the versioned preview promise. */
export function CitationPassage({ source, block }: { source: CitedSource; block?: number }) {
  const orgId = useContext(ChatOrgContext);
  const blocks = storedBlocks(source, block);
  if (blocks.length) return <PassageText blocks={blocks} />;
  if (source.snippet?.trim())
    return (
      <p className="line-clamp-4 leading-relaxed">
        <mark className={HIT_STYLE}>{source.snippet}</mark>
      </p>
    );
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
