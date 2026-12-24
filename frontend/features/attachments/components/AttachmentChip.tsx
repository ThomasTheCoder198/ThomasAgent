"use client";

import { FileCode, FileText, Image as ImageIcon, Loader2, Presentation, Sheet } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import type { ComponentProps, ReactNode } from "react";

import { Orb } from "@/components/Orb";
import { cn } from "@/lib/cn";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { isErrorCode } from "@/lib/errors/is-error-code";
import { PERCENT, formatBytes } from "@/lib/format";
import { useStorageFailureText } from "@/lib/storage/useStorageFailureText";
import type { Locale } from "@/i18n/config";

import type { ChatAttachment } from "../contract";
import { THUMB_CLASS } from "./ImageThumb";
import {
  ATTACHMENT_EXTENSIONS,
  ATTACHMENT_MAX_FILE_BYTES,
  ATTACHMENT_MAX_PER_CONVERSATION,
  ATTACHMENT_MAX_PER_MESSAGE,
} from "../upload-rules";
import { TIMEOUT_CODE, type AttachmentFailure } from "../useAttachmentQueue";

/** The library's smallest orb; it takes the type icon's slot while ragx reads the file. */
const CHIP_ORB_SIZE = 20;
const LIMIT_SCOPE_MESSAGE = "message";

const EXTENSION = /\.([^./\\]+)$/;
const ICON_CLASS = "text-muted-foreground size-4 shrink-0";
type IconKind = "text" | "sheet" | "slides" | "image" | "code";
const KINDS: Readonly<Record<string, IconKind>> = {
  csv: "sheet",
  xlsx: "sheet",
  pptx: "slides",
  png: "image",
  jpg: "image",
  jpeg: "image",
  html: "code",
  htm: "code",
  md: "code",
};
/** Docs and PDFs read as text, sheets as a grid, decks as slides, pictures as images, markup as code. */
const ICONS: Readonly<Record<IconKind, ReactNode>> = {
  text: <FileText aria-hidden className={ICON_CLASS} />,
  sheet: <Sheet aria-hidden className={ICON_CLASS} />,
  slides: <Presentation aria-hidden className={ICON_CLASS} />,
  image: <ImageIcon aria-hidden className={ICON_CLASS} />,
  code: <FileCode aria-hidden className={ICON_CLASS} />,
};

/** Pictures are the one kind whose chip shows the file itself; the rest only get their icon. */
export const isImageName = (name: string) =>
  KINDS[EXTENSION.exec(name)?.[1]?.toLowerCase() ?? ""] === "image";

export function typeIcon(name: string): ReactNode {
  return ICONS[KINDS[EXTENSION.exec(name)?.[1]?.toLowerCase() ?? ""] ?? "text"];
}

/** `PDF, DOCX, …` for the type refusal, from the contract list, never a literal. */
export const typesList = () =>
  [
    ...new Set(
      ATTACHMENT_EXTENSIONS.map((e) => e.slice(1).toUpperCase()).filter((e) => e !== "HTM" && e !== "JPEG"),
    ),
  ].join(", ");

/** Codes whose chip text is this feature's own plain words rather than the catalog sentence. */
const FAILURE_KEYS: Readonly<Record<string, "timeout" | "vision" | "noText" | "type" | "size">> = {
  [TIMEOUT_CODE]: "timeout",
  [ErrorCode.ATTACHMENT_VISION_UNAVAILABLE]: "vision",
  [ErrorCode.INGEST_NO_TEXT]: "noText",
  [ErrorCode.UNSUPPORTED_MEDIA_TYPE]: "type",
  // Core refuses an oversized file as `VALIDATION_FAILED` on `sizeBytes` (`too_large`).
  [ErrorCode.PAYLOAD_TOO_LARGE]: "size",
  [ErrorCode.VALIDATION_FAILED]: "size",
};

const catalogText = (code: string, locale: Locale) =>
  errorDefinitions[isErrorCode(code) ? code : ErrorCode.ATTACHMENT_FAILED].message[locale];

/** The localized reason of a failed chip: storage texts, the client's own reasons, else the catalog message. */
export function useAttachmentFailureText(): (failure: AttachmentFailure) => ReactNode {
  const t = useTranslations("attachments.failure");
  const locale = useLocale() as Locale;
  const storageText = useStorageFailureText();
  return (failure) => {
    if (failure.storage) return storageText(failure.storage);
    if (failure.code === ErrorCode.ATTACHMENT_LIMIT_REACHED)
      return failure.scope === LIMIT_SCOPE_MESSAGE
        ? t("perMessage", { max: ATTACHMENT_MAX_PER_MESSAGE })
        : t("perConversation", { max: ATTACHMENT_MAX_PER_CONVERSATION });
    const key = FAILURE_KEYS[failure.code];
    if (!key) return catalogText(failure.code, locale);
    return t(key, { size: formatBytes(ATTACHMENT_MAX_FILE_BYTES, locale) });
  };
}

/** What a ready attachment holds, in plain words: its pages, a large searched file, or an image. */
export function useReadyText(): (attachment: ChatAttachment | undefined) => string {
  const t = useTranslations("attachments.state");
  return (attachment) => {
    if (attachment?.mode === "image") return t("image");
    if (attachment?.mode === "indexed") return t("indexed");
    if (attachment?.mode === "inline" && attachment.pageCount)
      return t("pages", { count: attachment.pageCount });
    return t("ready");
  };
}

type ChipTone = "default" | "failed" | "expired";

type ChipBodyProps = {
  name: string;
  sizeBytes: number | undefined;
  /** The state, as text (colour only reinforces it). */
  state: ReactNode;
  tone?: ChipTone;
  /** Ragx is reading the file: the orb takes the icon's place. */
  working?: boolean;
  /** A request runs for this chip (Save to KB): a spinner takes the icon's place. */
  pending?: boolean;
  /** An image chip's thumbnail: takes the icon's slot (a little larger) unless the orb or spinner is there. */
  thumb?: ReactNode;
};

/** The spinner (a save runs) outranks the thumbnail (it is the file itself, so a draft keeps it while ragx reads), which outranks the orb and the type icon. */
function leadingOf({
  name,
  thumb,
  working,
  pending,
}: Pick<ChipBodyProps, "name" | "thumb" | "working" | "pending">) {
  if (pending) return <Loader2 aria-hidden className="text-muted-foreground size-4 shrink-0 animate-spin" />;
  if (thumb) return thumb;
  if (working) return <Orb state="working" size={CHIP_ORB_SIZE} className="block shrink-0" />;
  return typeIcon(name);
}

/** Icon, name and the mono meta line (size · state): the inside of every chip, draft or sent. */
export function ChipBody({
  name,
  sizeBytes,
  state,
  tone = "default",
  working,
  pending,
  thumb,
}: ChipBodyProps) {
  const locale = useLocale();
  const thumbnail = thumb !== undefined && !pending;
  return (
    <>
      <span className={cn("flex shrink-0 items-center justify-center", thumbnail ? THUMB_CLASS : "size-5")}>
        {leadingOf({ name, thumb, working, pending })}
      </span>
      <span className="flex min-w-0 flex-col text-left">
        <span
          className={cn("text-caption truncate leading-tight", tone === "expired" && "text-muted-foreground")}
          title={name}
        >
          {name}
        </span>
        <span
          className={cn(
            "tabular truncate text-xs leading-tight",
            tone === "failed" ? "text-destructive" : "text-muted-foreground",
          )}
        >
          {sizeBytes !== undefined && `${formatBytes(sizeBytes, locale)} · `}
          {state}
        </span>
      </span>
    </>
  );
}

/** The paper tag's frame: 4px corners, one hairline, the card fill; dashed once the file has expired. */
export function chipFrame(tone: ChipTone = "default") {
  return cn(
    "bg-card relative flex min-h-9 max-w-60 min-w-0 shrink-0 items-center gap-2 overflow-hidden rounded-sm border py-1 pr-1 pl-2 max-md:min-h-11 max-md:max-w-[70vw]",
    tone === "failed" && "border-destructive/40",
    tone === "expired" && "border-dashed",
    tone === "default" && "border-border",
  );
}

/** A 2px brand bar along the chip's bottom edge: the upload's share sent so far. */
export function ChipProgress({ ratio }: { ratio: number }) {
  return (
    <span aria-hidden className="absolute inset-x-0 bottom-0 h-0.5">
      <span
        className="bg-brand block h-full motion-safe:transition-[width]"
        style={{ width: `${Math.min(1, Math.max(0, ratio)) * PERCENT}%` }}
      />
    </span>
  );
}

export function AttachmentChip({
  tone = "default",
  className,
  ...props
}: ComponentProps<"div"> & { tone?: ChipTone }) {
  return <div className={cn(chipFrame(tone), className)} {...props} />;
}
