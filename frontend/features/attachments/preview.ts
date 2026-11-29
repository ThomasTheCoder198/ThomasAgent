import { createContext } from "react";

import type { ChatAttachment } from "./contract";

/** What the evidence panel is asked to show: a stored attachment of a sent message, or a draft still in the tray. */
export type SentTarget = {
  source: "sent";
  id: string;
  conversationId: string;
  name: string;
  /** Unknown for a citation: it names the file and its id only. */
  mediaType: string | null;
  sizeBytes: number | null;
  pageCount: number | null;
};
export type PreviewTarget = SentTarget | { source: "local"; file: File };

export const sentTarget = (a: ChatAttachment): SentTarget => ({
  source: "sent",
  id: a.id,
  conversationId: a.conversationId,
  name: a.name,
  mediaType: a.mediaType,
  sizeBytes: a.sizeBytes,
  pageCount: a.pageCount ?? null,
});

/** Opens the evidence panel on an attachment; undefined where no panel exists (the widget, a bare message). */
export const AttachmentPreviewContext = createContext<((target: PreviewTarget) => void) | undefined>(
  undefined,
);

export type PreviewKind = "image" | "text" | "document";

const EXTENSION = /\.([^./\\]+)$/;
const IMAGE_EXTENSIONS: ReadonlySet<string> = new Set(["png", "jpg", "jpeg"]);
/** Plain text keeps its whitespace; every other type arrives as extracted Markdown. */
const TEXT_EXTENSIONS: ReadonlySet<string> = new Set(["txt"]);
/** A draft has no extraction yet, so only what the browser can read as text is previewed before sending. */
const LOCAL_TEXT_EXTENSIONS: ReadonlySet<string> = new Set(["txt", "md", "csv"]);

const extensionOf = (name: string) => EXTENSION.exec(name)?.[1]?.toLowerCase() ?? "";

/** A draft shows its raw bytes as text (only `.md` stays Markdown); a stored file shows core's extracted Markdown. */
export function previewKind(name: string, source: PreviewTarget["source"] = "sent"): PreviewKind {
  const extension = extensionOf(name);
  if (IMAGE_EXTENSIONS.has(extension)) return "image";
  if (TEXT_EXTENSIONS.has(extension)) return "text";
  return source === "local" && extension !== "md" ? "text" : "document";
}

/** Pictures and plain-text files of a draft can be read right in the browser; the rest wait for core's extraction. */
export function isLocallyPreviewable(name: string): boolean {
  return previewKind(name) === "image" || LOCAL_TEXT_EXTENSIONS.has(extensionOf(name));
}

export const targetName = (target: PreviewTarget) =>
  target.source === "sent" ? target.name : target.file.name;

/** `[trang N]` and `[sheet NAME]` lines of the extracted Markdown (the same grammar core's page splitter reads). */
const MARKER = /^\[(?:trang (\d+)|sheet ([^\]\n]+))\][ \t]*$/gm;
const BLANK_LINE = /\r?\n[ \t]*\r?\n/;

export type DocumentPart =
  { type: "page"; page: number } | { type: "sheet"; name: string } | { type: "block"; text: string };

/** Splits extracted Markdown into page/sheet labels and blank-line blocks, so a table stays one block. */
export function documentParts(markdown: string): DocumentPart[] {
  const parts: DocumentPart[] = [];
  const pushBlocks = (text: string) => {
    for (const chunk of text.split(BLANK_LINE))
      if (chunk.trim()) parts.push({ type: "block", text: chunk.trim() });
  };
  let from = 0;
  for (const match of markdown.matchAll(MARKER)) {
    pushBlocks(markdown.slice(from, match.index));
    parts.push(match[1] ? { type: "page", page: Number(match[1]) } : { type: "sheet", name: match[2] ?? "" });
    from = match.index + match[0].length;
  }
  pushBlocks(markdown.slice(from));
  return parts;
}

/** Letters and digits only: Markdown punctuation, pipes and whitespace differ between a stored passage and the page. */
const bare = (text: string) => text.replace(/[^\p{L}\p{N}]+/gu, "").toLowerCase();
/** A passage is found by its opening, which is long enough to be unique and short enough to survive trimming. */
const MATCH_PREFIX_CHARS = 48;
const MIN_BLOCK_CHARS = 12;

/** Whether a rendered block is (part of) a cited passage: it holds the passage's opening, or sits inside it. */
export function blockIsCited(block: string, passages: readonly string[]): boolean {
  const own = bare(block);
  if (own.length === 0) return false;
  return passages.some((passage) => {
    const cited = bare(passage);
    if (cited.length === 0) return false;
    return (
      own.includes(cited.slice(0, MATCH_PREFIX_CHARS)) ||
      (own.length >= MIN_BLOCK_CHARS && cited.includes(own))
    );
  });
}
