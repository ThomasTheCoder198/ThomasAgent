import type { IncomingMessage, ServerResponse } from "node:http";

import { attachmentIdOf } from "../../features/attachments/upload-rules.ts";
import type { ChatMessage } from "../../features/chat/contract.ts";
import type { ChatAttachment, CitationLocator } from "../../lib/core/types.ts";
import { ErrorCode } from "../../lib/errors/codes.gen.ts";
import { attachmentForRun } from "../attachments.ts";
import { pacing } from "../config.ts";
import { sendError } from "../http.ts";
import { streamText, type RunClock, type Writer } from "./writer.ts";

/**
 * Core's `Begin` for file parts (M5 R1, R7, R8) and a scripted answer that cites the attached pages. Real core
 * resolves the parts against `chat_attachments`; the fake reads `mock-core/attachments.ts`. A message carrying
 * `[mock:no-vision]` plays an Agent with neither a vision chat model nor a `vision` role.
 */
export const NO_VISION_MARKER = "[mock:no-vision]";

const textOf = (message: ChatMessage) =>
  message.parts.flatMap((p) => (p.type === "text" ? [p.text] : [])).join(" ");

/** The attachments a user message names, or the refusal core answers before it stores anything. */
export function resolveAttachments(
  orgId: string,
  chatId: string,
  message: ChatMessage,
): { files: ChatAttachment[] } | { refusal: ErrorCode } {
  const files: ChatAttachment[] = [];
  for (const part of message.parts) {
    if (part.type !== "file") continue;
    const id = attachmentIdOf(part.url);
    const record = id ? attachmentForRun(orgId, chatId, id) : undefined;
    if (!record) return { refusal: ErrorCode.ATTACHMENT_NOT_FOUND };
    if (record.status !== "ready") return { refusal: ErrorCode.ATTACHMENT_NOT_READY };
    files.push(record);
  }
  if (files.some((f) => f.mode === "image") && textOf(message).includes(NO_VISION_MARKER))
    return { refusal: ErrorCode.ATTACHMENT_VISION_UNAVAILABLE };
  return { files };
}

/** The message's attachments, or undefined once the refusal is written (core stores nothing then). */
export function attachedOrRefused(
  req: IncomingMessage,
  res: ServerResponse,
  resolved: ReturnType<typeof resolveAttachments>,
): ChatAttachment[] | undefined {
  if ("files" in resolved) return resolved.files;
  sendError(req, res, resolved.refusal);
  return undefined;
}

/** An attachment page as core registers it (R7 amendment): `attachmentId`, no KB, the passage as `snippet`. */
function pageSource(file: ChatAttachment, page: number): CitationLocator {
  return {
    attachmentId: file.id,
    fileId: file.id,
    kbId: "",
    fileName: file.name,
    kbName: "",
    section: [],
    pageStart: page,
    pageEnd: page,
    blockIds: [],
    score: 1,
    snippet: `Trang ${page} của ${file.name}: Bên B thanh toán trong 30 ngày kể từ ngày nhận hóa đơn hợp lệ.`,
    locators: [],
  };
}

/** Answers from the first readable attachment, citing its first page as `[1]`. */
export async function runAttachmentAnswer(
  writer: Writer,
  clock: RunClock,
  runId: string,
  files: ChatAttachment[],
) {
  writer.write({ type: "start", messageMetadata: { runId } });
  if (!(await clock.wait(pacing.firstChunk))) return;
  const readable = files.filter((f) => f.mode !== "image");
  readable.forEach((file, index) => {
    const locator = pageSource(file, 1);
    writer.write({
      type: "source-document",
      sourceId: `S${index + 1}`,
      mediaType: file.mediaType,
      title: file.name,
      filename: file.name,
      providerMetadata: { thomas: JSON.parse(JSON.stringify(locator)) },
    });
  });
  const answer = readable.length
    ? `Theo tệp đính kèm, Bên B thanh toán trong 30 ngày kể từ ngày nhận hóa đơn.[1]`
    : `Ảnh đính kèm cho thấy một bảng giá; tôi chưa đọc được chi tiết.`;
  await streamText(writer, clock, `${runId}-t1`, answer, pacing.textWord);
  writer.write({ type: "finish" });
}
