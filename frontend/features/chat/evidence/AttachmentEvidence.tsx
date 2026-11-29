"use client";

import { useTranslations } from "next-intl";

import { AttachmentDocument } from "./AttachmentDocument";
import type { PreviewTarget } from "@/features/attachments/preview";
import { citedSource } from "../citation-source";
import { CitationPassage } from "../components/CitationPassage";
import type { Citation } from "../run-view";

/** What the panel knows of an attachment's lifetime; only `expired` changes the view. */
export type AttachmentStatusOf = (attachmentId: string) => unknown;

/** "Page 2", "Pages 2–3", or nothing when the source has no page (a sheet or plain text). */
export function useAttachmentPlace() {
  const t = useTranslations("attachments.evidence");
  return (locator: NonNullable<Citation["locator"]>) => {
    const { pageStart, pageEnd } = locator;
    if (!pageStart) return locator.section.join(" › ");
    if (pageEnd && pageEnd !== pageStart) return t("pages", { start: pageStart, end: pageEnd });
    return t("page", { page: pageStart });
  };
}

/**
 * The evidence of an attachment citation (R7 amendment): the file is temporary and has no KB preview, so the view is
 * the cited passage alone, from the run record. No page preview, no bbox, no download, no "open in KB".
 */
export function AttachmentEvidence({
  orgId,
  conversationId,
  citation,
  selectedBlock,
  expired,
}: {
  orgId: string;
  conversationId: string;
  citation: Citation;
  selectedBlock: number | undefined;
  expired: boolean;
}) {
  const t = useTranslations("attachments.evidence");
  const source = citedSource(citation);
  const attachmentId = citation.locator?.attachmentId;
  const passage = <CitationPassage source={source} block={selectedBlock} />;
  if (expired || !attachmentId)
    return (
      <div className="flex flex-col gap-3 p-4">
        {expired && <p className="text-muted-foreground text-caption">{t("expired")}</p>}
        {passage}
      </div>
    );
  const target: PreviewTarget = {
    source: "sent",
    id: attachmentId,
    conversationId,
    name: citation.fileName,
    mediaType: null,
    sizeBytes: null,
    pageCount: null,
  };
  return (
    <div className="p-3 @lg:p-4">
      <AttachmentDocument
        key={`${attachmentId}`}
        orgId={orgId}
        target={target}
        passages={citedPassages(citation, selectedBlock)}
        unmatched={<div className="mb-3">{passage}</div>}
      />
    </div>
  );
}

/** The stored text of the cited block (all of them without a `[n.k]`), else the snippet: what to find in the file. */
export function citedPassages(citation: Citation, block: number | undefined): string[] {
  const ids = citation.locator?.blockIds ?? [];
  const exact = block !== undefined && Number.isInteger(block) ? ids[block - 1] : undefined;
  const stored = (citation.blocks ?? []).filter((b) => exact === undefined || b.blockId === exact);
  const texts = stored.map((b) => b.text).filter((text) => text.trim());
  const snippet = citation.locator?.snippet;
  return texts.length > 0 ? texts : snippet?.trim() ? [snippet] : [];
}
