"use client";

import { useTranslations } from "next-intl";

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
  citation,
  selectedBlock,
  expired,
}: {
  citation: Citation;
  selectedBlock: number | undefined;
  expired: boolean;
}) {
  const t = useTranslations("attachments.evidence");
  return (
    <div className="flex flex-col gap-3 p-4">
      {expired && <p className="text-muted-foreground text-caption">{t("expired")}</p>}
      <CitationPassage source={citedSource(citation)} block={selectedBlock} />
    </div>
  );
}
