"use client";

import { useLocale, useTranslations } from "next-intl";

import { formatBytes } from "@/lib/format";

import { type PreviewTarget } from "../preview";

/** Under the panel's file name: size, type and pages in mono. A draft knows only what the browser knows. */
export function AttachmentPreviewMeta({ target }: { target: PreviewTarget }) {
  const t = useTranslations("attachments.state");
  const locale = useLocale();
  const size = target.source === "sent" ? target.sizeBytes : target.file.size;
  const type = target.source === "sent" ? target.mediaType : target.file.type;
  const pages = target.source === "sent" ? target.pageCount : null;
  const parts = [
    size === null ? null : formatBytes(size, locale),
    type || null,
    pages ? t("pages", { count: pages }) : null,
  ].filter(Boolean);
  return <p className="tabular text-muted-foreground mt-1 truncate text-xs">{parts.join(" · ")}</p>;
}
