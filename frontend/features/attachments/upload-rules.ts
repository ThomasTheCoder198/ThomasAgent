/** Mirrors contracts/chat-attachment.json (core and ragx enforce it; upload-rules.test.ts fails when they drift). */
export const ATTACHMENT_MAX_PER_MESSAGE = 20;
export const ATTACHMENT_MAX_PER_CONVERSATION = 100;
export const ATTACHMENT_MAX_FILE_BYTES = 104_857_600;
export const ATTACHMENT_EXTENSIONS = [
  ".pdf",
  ".docx",
  ".xlsx",
  ".csv",
  ".pptx",
  ".md",
  ".txt",
  ".html",
  ".htm",
  ".png",
  ".jpg",
  ".jpeg",
] as const;
/** The only URL a chat file part may carry (R7): core resolves it; a `data:` or `https:` URL is refused. */
export const ATTACHMENT_URL_SCHEME = "attachment:";

export const ATTACHMENT_ACCEPT = ATTACHMENT_EXTENSIONS.join(",");

/** Why a picked file never became a chip; the per-file ones name it, the count ones speak for the batch. */
export type AttachmentProblem =
  { reason: "type" | "size" | "empty"; name: string } | { reason: "perMessage" | "perConversation" };

const EXTENSION = /\.[^./\\]+$/;

function fileProblem(file: { name: string; size: number }): "type" | "size" | "empty" | null {
  const extension = EXTENSION.exec(file.name)?.[0]?.toLowerCase();
  if (!extension || !(ATTACHMENT_EXTENSIONS as readonly string[]).includes(extension)) return "type";
  if (file.size === 0) return "empty";
  if (file.size > ATTACHMENT_MAX_FILE_BYTES) return "size";
  return null;
}

/**
 * The client check before any byte leaves the browser. `existing.message` counts the chips already in the tray,
 * `existing.conversation` the conversation's stored attachments plus the tray. Files past either cap are dropped
 * from the end (the first ones are kept), with one count problem for the batch.
 */
export function validateAttachments<F extends { name: string; size: number }>(
  files: readonly F[],
  existing: { message: number; conversation: number },
): { accepted: F[]; problems: AttachmentProblem[] } {
  const accepted: F[] = [];
  const problems: AttachmentProblem[] = [];
  let overCap: "perMessage" | "perConversation" | undefined;
  for (const file of files) {
    const reason = fileProblem(file);
    if (reason) {
      problems.push({ reason, name: file.name });
      continue;
    }
    if (existing.conversation + accepted.length >= ATTACHMENT_MAX_PER_CONVERSATION)
      overCap ??= "perConversation";
    else if (existing.message + accepted.length >= ATTACHMENT_MAX_PER_MESSAGE) overCap ??= "perMessage";
    else accepted.push(file);
  }
  if (overCap) problems.push({ reason: overCap });
  return { accepted, problems };
}

export const attachmentUrl = (id: string) => `${ATTACHMENT_URL_SCHEME}${id}`;

/** The attachment id of a file part's URL, or undefined when it is not an `attachment:` URL. */
export function attachmentIdOf(url: string): string | undefined {
  return url.startsWith(ATTACHMENT_URL_SCHEME) ? url.slice(ATTACHMENT_URL_SCHEME.length) : undefined;
}
