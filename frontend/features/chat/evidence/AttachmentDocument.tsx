"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { Skeleton } from "@/components/ui/Skeleton";
import { attachmentImageUrl, getAttachmentContent } from "@/features/attachments/api";
import { useObjectUrl } from "@/features/attachments/components/ImageThumb";
import {
  blockIsCited,
  documentParts,
  previewKind,
  targetName,
  type DocumentPart,
  type PreviewKind,
  type PreviewTarget,
} from "@/features/attachments/preview";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { cn } from "@/lib/cn";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { describeError } from "@/lib/notify";

import { MarkdownBlock } from "./MarkdownBlock";

/** Core says the file is gone (expired or deleted) or cannot be turned into text; neither is an error to retry. */
const GONE_CODES: ReadonlySet<string> = new Set([ErrorCode.ATTACHMENT_NOT_FOUND]);
const HTTP_UNSUPPORTED_MEDIA_TYPE = 415;
const HTTP_UNPROCESSABLE = 422;
const UNPREVIEWABLE_STATUSES: ReadonlySet<number> = new Set([
  HTTP_UNSUPPORTED_MEDIA_TYPE,
  HTTP_UNPROCESSABLE,
]);

type DocState =
  | { status: "loading" }
  | { status: "ready"; markdown: string | null; truncated: boolean }
  | { status: "gone" }
  | { status: "unavailable" }
  | { status: "error"; error: unknown };

function failureState(error: unknown): DocState {
  if (error instanceof ApiError && GONE_CODES.has(error.code)) return { status: "gone" };
  if (error instanceof ApiError && UNPREVIEWABLE_STATUSES.has(error.status)) return { status: "unavailable" };
  return { status: "error", error };
}

/** The text of a file: core's extraction for a stored one, the browser's own read of a draft. */
function useDocumentText(orgId: string, target: PreviewTarget, enabled: boolean): DocState {
  const locale = useLocale() as Locale;
  const [state, setState] = useState<DocState>({ status: "loading" });
  const id = target.source === "sent" ? target.id : undefined;
  const conversationId = target.source === "sent" ? target.conversationId : undefined;
  const file = target.source === "local" ? target.file : undefined;
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const done = (next: DocState) => {
      if (!controller.signal.aborted) setState(next);
    };
    const read = file
      ? file.text().then((text) => done({ status: "ready", markdown: text, truncated: false }))
      : getAttachmentContent(
          { orgId, conversationId: conversationId ?? "" },
          id ?? "",
          locale,
          controller.signal,
        ).then((content) =>
          done({ status: "ready", markdown: content.markdown, truncated: content.truncated }),
        );
    read.catch((error: unknown) => done(failureState(error)));
    return () => controller.abort();
  }, [orgId, conversationId, id, file, locale, enabled]);
  return state;
}

const PAPER =
  "bg-page text-page-ink shadow-page text-caption relative min-w-0 rounded-sm px-4 pt-4 pb-6 leading-relaxed @lg:px-6 @lg:pt-6 @lg:pb-8";
const HIT = "bg-page-hit animate-hit outline-kb outline-2";

function Note({ children }: { children: ReactNode }) {
  return <p className="text-muted-foreground text-caption mb-3">{children}</p>;
}

/** The label above a page or sheet: quiet mono text and a hairline, so a long file reads in sections. */
function PartLabel({ part }: { part: Exclude<DocumentPart, { type: "block" }> }) {
  const t = useTranslations("attachments.evidence");
  const text = part.type === "page" ? t("page", { page: part.page }) : t("sheet", { name: part.name });
  return (
    <p className="tabular border-page-ink/15 mt-5 mb-2 border-t pt-2 text-xs opacity-70 first:mt-0 first:border-t-0 first:pt-0">
      {text}
    </p>
  );
}

function Blocks({
  parts,
  kind,
  passages,
  firstHit,
}: {
  parts: readonly DocumentPart[];
  kind: PreviewKind;
  passages: readonly string[];
  firstHit: { current: HTMLDivElement | null };
}) {
  let seen = false;
  return parts.map((part, index) => {
    if (part.type !== "block") return <PartLabel key={index} part={part} />;
    const hit = blockIsCited(part.text, passages);
    const first = hit && !seen;
    seen ||= hit;
    return (
      <div
        key={index}
        ref={first ? firstHit : undefined}
        data-hit={hit}
        className={cn("relative mb-2 rounded-sm last:mb-0", hit && HIT)}
      >
        {kind === "text" ? (
          <pre className="tabular text-xs break-words whitespace-pre-wrap">{part.text}</pre>
        ) : (
          <MarkdownBlock text={part.text} />
        )}
      </div>
    );
  });
}

function scrollToHit(element: HTMLElement | null) {
  const calm = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  element?.scrollIntoView?.({ block: "center", behavior: calm ? "auto" : "smooth" });
}

function ImagePage({ src, name }: { src: string; name: string }) {
  const t = useTranslations("attachments");
  const [failed, setFailed] = useState(false);
  if (failed) return <Note>{t("imageError")}</Note>;
  return (
    <div className={cn(PAPER, "p-2 @lg:p-2")}>
      {/* eslint-disable-next-line @next/next/no-img-element -- a session-cookie route or a blob: URL, neither fit next/image */}
      <img
        src={src}
        alt={name}
        decoding="async"
        onError={() => setFailed(true)}
        className="mx-auto block h-auto max-h-[70vh] w-full object-contain"
      />
    </div>
  );
}

function ErrorState({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  const t = useTranslations("attachments");
  const locale = useLocale() as Locale;
  const { title, requestId } = describeError(error, locale);
  return (
    <div role="alert" className="flex flex-col items-start gap-2">
      <p className="text-destructive text-sm">{title}</p>
      {requestId && (
        <p className="tabular text-muted-foreground text-xs">{t("evidence.requestId", { id: requestId })}</p>
      )}
      <Button variant="outline" size="sm" onClick={onRetry}>
        {t("retry")}
      </Button>
    </div>
  );
}

type Props = {
  orgId: string;
  target: PreviewTarget;
  /** Stored passages of a citation: the blocks holding them are highlighted and scrolled into view. */
  passages?: readonly string[];
  /** Shown above the page when no block of it holds the passage (or the page cannot load): today's passage-only view. */
  unmatched?: ReactNode;
};

function PictureDocument({ orgId, target }: { orgId: string; target: PreviewTarget }) {
  const localUrl = useObjectUrl(target.source === "local" ? target.file : undefined);
  const src =
    target.source === "sent"
      ? attachmentImageUrl({ orgId, conversationId: target.conversationId }, target.id)
      : localUrl;
  return src ? (
    <ImagePage src={src} name={targetName(target)} />
  ) : (
    <Skeleton aria-busy className="bg-page/60 h-48" />
  );
}

/** What stands in for the page when there is none to draw: the wait, the expiry, the failure or the empty file. */
function NoPage({
  state,
  unmatched,
  onRetry,
}: {
  state: DocState;
  unmatched: ReactNode;
  onRetry: () => void;
}) {
  const t = useTranslations("attachments.evidence");
  if (state.status === "loading") return <Skeleton aria-busy className="bg-page/60 h-80" />;
  if (state.status === "gone") return <Note>{t("expired")}</Note>;
  return (
    <>
      {unmatched}
      {state.status === "error" ? (
        <ErrorState error={state.error} onRetry={onRetry} />
      ) : (
        <Note>{t("unavailable")}</Note>
      )}
    </>
  );
}

function TextDocument({ orgId, target, passages = [], unmatched, onRetry }: Props & { onRetry: () => void }) {
  const t = useTranslations("attachments.evidence");
  const kind = previewKind(targetName(target), target.source);
  const state = useDocumentText(orgId, target, true);
  const firstHit = useRef<HTMLDivElement>(null);
  const text = state.status === "ready" ? state.markdown : null;
  const parts = text ? documentParts(text) : [];
  const matched = parts.some((part) => part.type === "block" && blockIsCited(part.text, passages));

  useEffect(() => {
    if (matched) scrollToHit(firstHit.current);
  }, [matched, state.status]);

  if (state.status !== "ready" || !text?.trim())
    return <NoPage state={state} unmatched={unmatched} onRetry={onRetry} />;
  return (
    <>
      {!matched && unmatched}
      {state.truncated && <Note>{t("truncated")}</Note>}
      <div className={PAPER}>
        <Blocks parts={parts} kind={kind} passages={passages} firstHit={firstHit} />
      </div>
    </>
  );
}

function Document(props: Props & { onRetry: () => void }) {
  const kind = previewKind(targetName(props.target), props.target.source);
  if (kind === "image") return <PictureDocument orgId={props.orgId} target={props.target} />;
  return <TextDocument {...props} />;
}

/**
 * The whole attachment on light paper: a picture at panel width, plain text with its whitespace, or the extracted
 * Markdown (headings, lists, a sheet's table). Core cuts long files short and has no text for large ones; both
 * say so in plain words, as do an expired file and a failed read (with Retry and the request id).
 */
export function AttachmentDocument(props: Props) {
  const [attempt, setAttempt] = useState(0);
  // A retry remounts the reader, which starts from "loading" again.
  return <Document key={attempt} {...props} onRetry={() => setAttempt((n) => n + 1)} />;
}
