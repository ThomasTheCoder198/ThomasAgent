import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import {
  ATTACHMENT_EXTENSIONS,
  ATTACHMENT_MAX_FILE_BYTES,
  ATTACHMENT_MAX_PER_CONVERSATION,
} from "../features/attachments/upload-rules.ts";
import type { ChatAttachment, ChatAttachmentInput, ChatAttachmentUpload } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { listAgentsOf } from "./agents.ts";
import { mockConfig } from "./config.ts";
import { getConversation } from "./conversations.ts";
import { deleteObject, getObject } from "./fake-s3.ts";
import {
  HTTP_OK,
  readJson,
  sendData,
  sendError,
  sendErrorDetails,
  sendFieldError,
  sendNoContent,
  sendPage,
} from "./http.ts";
import { copyIntoKb } from "./knowledge-bases.ts";

/**
 * Core's chat attachment routes (M5 5.2-4; limits from `features/attachments/upload-rules.ts`, drift-tested against the contract) over the fake S3 bucket `chat-attachments`. Ragx's reading is faked by
 * time: a confirmed file is `processing` for `READ_MS` (times `MOCK_CORE_SPEED`), then `ready`. File names steer the
 * outcome so e2e and browser checks can reach every chip state: `*slow*` reads for a minute, `*unreadable*` fails
 * with `INGEST_NO_TEXT`, `*large*` is `indexed`; images are `image`, everything else `inline` (PDF/DOCX/PPTX 3 pages).
 */
const HTTP_CREATED = 201;
const HTTP_ACCEPTED = 202;
const BUCKET_URL_PATH = "/__mock/s3/chat-attachments";
const MOCK_SIGNATURE = "mock";
const POLICY_KEY_FIELD = "$key";
const UPLOAD_TTL_MS = 900_000;
const READ_MS = 2500;
const SLOW_READ_MS = 60_000;
const RETENTION_MS = 2_592_000_000;
const PAGED_PAGES = 3;
const IMAGE_EXTENSIONS = new Set([".png", ".jpg", ".jpeg"]);
const PAGED_EXTENSIONS = new Set([".pdf", ".docx", ".pptx"]);
const MEDIA_TYPES: Readonly<Record<string, string>> = {
  ".pdf": "application/pdf",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".csv": "text/csv",
  ".md": "text/markdown",
  ".txt": "text/plain",
  ".html": "text/html",
  ".htm": "text/html",
  ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
  ".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
};
const EXTENSION = /\.[^./\\]+$/;

type Stored = ChatAttachment & { orgId: string; key: string; readyAt?: number };

const attachments = new Map<string, Stored>();

export function resetAttachments() {
  attachments.clear();
}

const extensionOf = (name: string) => EXTENSION.exec(name)?.[0]?.toLowerCase() ?? "";
/** The fake's own bookkeeping, never sent: core's answer is the `ChatAttachment` alone. */
const HIDDEN: ReadonlySet<string> = new Set(["orgId", "key", "readyAt"]);
const visible = (stored: Stored): ChatAttachment =>
  Object.fromEntries(Object.entries(stored).filter(([name]) => !HIDDEN.has(name))) as ChatAttachment;
const ofConversation = (orgId: string, conversationId: string) =>
  [...attachments.values()].filter((a) => a.orgId === orgId && a.conversationId === conversationId);

/** Ragx finishes reading once its time has come; the outcome follows the file name (see the module comment). */
function advance(stored: Stored): Stored {
  if (stored.status !== "processing" || stored.readyAt === undefined || Date.now() < stored.readyAt)
    return stored;
  const extension = extensionOf(stored.name);
  let next: Partial<ChatAttachment> = { status: "ready", mode: "inline", pageCount: 1 };
  if (stored.name.includes("unreadable"))
    next = { status: "failed", errorCode: ErrorCode.INGEST_NO_TEXT, mode: null };
  else if (IMAGE_EXTENSIONS.has(extension)) next = { status: "ready", mode: "image", pageCount: null };
  else if (stored.name.includes("large")) next = { status: "ready", mode: "indexed", pageCount: null };
  else if (PAGED_EXTENSIONS.has(extension))
    next = { status: "ready", mode: "inline", pageCount: PAGED_PAGES };
  const updated = { ...stored, ...next, readyAt: undefined };
  attachments.set(stored.id, updated);
  return updated;
}

/** The record the chat handler resolves a file part against (R1); undefined when it is not this conversation's. */
export function attachmentForRun(
  orgId: string,
  conversationId: string,
  id: string,
): ChatAttachment | undefined {
  const stored = attachments.get(id);
  if (!stored || stored.orgId !== orgId || stored.conversationId !== conversationId) return undefined;
  return visible(advance(stored));
}

function refusal(input: ChatAttachmentInput | undefined, orgId: string, conversationId: string) {
  if (!input || typeof input.name !== "string" || typeof input.sizeBytes !== "number")
    return { code: ErrorCode.VALIDATION_FAILED, field: "name" };
  if (!(ATTACHMENT_EXTENSIONS as readonly string[]).includes(extensionOf(input.name)))
    return { code: ErrorCode.UNSUPPORTED_MEDIA_TYPE };
  if (input.sizeBytes <= 0 || input.sizeBytes > ATTACHMENT_MAX_FILE_BYTES)
    return { code: ErrorCode.VALIDATION_FAILED, field: "sizeBytes" };
  if (ofConversation(orgId, conversationId).length >= ATTACHMENT_MAX_PER_CONVERSATION)
    return { code: ErrorCode.ATTACHMENT_LIMIT_REACHED };
  return undefined;
}

/** `POST …/conversations/{id}/attachments`: reserve the attachment and hand out a presigned POST. */
export async function createAttachment(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
) {
  const input = await readJson<ChatAttachmentInput>(req);
  const refused = refusal(input, orgId, conversationId);
  if (refused || !input) return sendRefusal(req, res, refused);
  const id = randomUUID();
  const key = `${orgId}/${conversationId}/${id}`;
  const at = new Date();
  const record: Stored = {
    id,
    conversationId,
    name: input.name,
    mediaType: MEDIA_TYPES[extensionOf(input.name)] ?? "application/octet-stream",
    sizeBytes: input.sizeBytes,
    status: "uploading",
    mode: null,
    pageCount: null,
    errorCode: null,
    createdAt: at.toISOString(),
    expiresAt: new Date(at.getTime() + RETENTION_MS).toISOString(),
    orgId,
    key,
  };
  attachments.set(id, record);
  sendData(res, ticketFor(record), HTTP_CREATED);
}

/** The presigned POST: the policy pins the key and the exact size, like ragx's. */
function ticketFor(record: Stored): ChatAttachmentUpload {
  const policy = {
    expiration: new Date(Date.now() + UPLOAD_TTL_MS).toISOString(),
    conditions: [
      ["eq", POLICY_KEY_FIELD, record.key],
      ["content-length-range", record.sizeBytes, record.sizeBytes],
    ],
  };
  return {
    attachment: visible(record),
    upload: {
      url: `${mockConfig.publicUrl}${BUCKET_URL_PATH}`,
      fields: {
        key: record.key,
        policy: Buffer.from(JSON.stringify(policy)).toString("base64"),
        "x-amz-signature": MOCK_SIGNATURE,
      },
    },
    expiresAt: new Date(Date.now() + UPLOAD_TTL_MS).toISOString(),
  };
}

/** Core's refusals of a presign: the size as a field error, the limit with its scope, the type as is. */
function sendRefusal(req: IncomingMessage, res: ServerResponse, refused: ReturnType<typeof refusal>) {
  if (refused?.code === ErrorCode.VALIDATION_FAILED)
    return sendFieldError(req, res, refused.code, [{ field: refused.field ?? "", code: "too_large" }]);
  if (refused?.code === ErrorCode.ATTACHMENT_LIMIT_REACHED)
    return sendErrorDetails(req, res, refused.code, { scope: "conversation" });
  return sendError(req, res, refused?.code ?? ErrorCode.VALIDATION_FAILED);
}

function found(req: IncomingMessage, res: ServerResponse, orgId: string, conversationId: string, id: string) {
  const stored = attachments.get(id);
  if (stored && stored.orgId === orgId && stored.conversationId === conversationId) return advance(stored);
  sendError(req, res, ErrorCode.ATTACHMENT_NOT_FOUND);
  return undefined;
}

/** `POST …/attachments/{id}/confirm`: the bytes are in storage; ragx starts reading. Idempotent. */
export function confirmAttachment(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (!stored) return;
  if (stored.status !== "uploading") return sendData(res, visible(stored));
  if (!getObject(stored.key))
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "file", code: "MISSING" }]);
  const delay = (stored.name.includes("slow") ? SLOW_READ_MS : READ_MS) * mockConfig.speed;
  const next: Stored = { ...stored, status: "processing", readyAt: Date.now() + delay };
  attachments.set(id, next);
  sendData(res, visible(next));
}

export function getAttachment(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (stored) sendData(res, visible(stored));
}

/** One page of the conversation's attachments, oldest first (core's order). */
export function listAttachments(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
) {
  const items = ofConversation(orgId, conversationId).map((a) => visible(advance(a)));
  sendPage(req, res, items, {
    defaultLimit: ATTACHMENT_MAX_PER_CONVERSATION,
    maxLimit: ATTACHMENT_MAX_PER_CONVERSATION,
  });
}

export function deleteAttachment(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (!stored) return;
  attachments.delete(id);
  deleteObject(stored.key);
  sendNoContent(res);
}

/** `POST …/attachments/{id}/save-to-kb`: copy into the conversation Agent's KB (R10), 202 `SavedToKb`. */
export function saveAttachmentToKb(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (!stored) return;
  const object = getObject(stored.key);
  const agentId = getConversation(orgId, conversationId)?.agentId;
  const kbId = listAgentsOf(orgId).find((a) => a.id === agentId)?.kbId;
  if (stored.status !== "ready" || !object) return sendError(req, res, ErrorCode.ATTACHMENT_NOT_READY);
  const copied = kbId ? copyIntoKb(orgId, kbId, stored.name, object.bytes) : undefined;
  if (!copied) return sendError(req, res, ErrorCode.CONVERSATION_NOT_FOUND);
  const { file, kbName } = copied;
  sendData(
    res,
    { fileId: file.id, kbId: file.kbId, kbName, fileName: file.name, status: file.status },
    HTTP_ACCEPTED,
  );
}

const CANNED_SHEETS = [
  "[sheet Giá]",
  "",
  "| Mặt hàng | Số lượng | Đơn giá |",
  "| --- | --- | --- |",
  "| Bút bi | 120 | 4.500 |",
  "| Vở kẻ ngang | 80 | 12.000 |",
  "",
  "[sheet Tổng]",
  "",
  "| Quý | Doanh thu |",
  "| --- | --- |",
  "| Q1 | 1.500.000 |",
  "| Q2 | 2.250.000 |",
].join("\n");
const CANNED_PAGES = [
  "[trang 1]",
  "",
  "# Hợp đồng mẫu",
  "",
  "Hai bên thống nhất các điều khoản dưới đây, gồm **giá**, thời hạn và phạt vi phạm.",
  "",
  "- Thời hạn: 12 tháng",
  "- Thanh toán: chuyển khoản",
  "",
  "[trang 2]",
  "",
  "## Phạt vi phạm",
  "",
  "Bên vi phạm chịu phạt 8% giá trị hợp đồng.",
].join("\n");
const CANNED_ASSETS_BY_EXTENSION: Readonly<Record<string, string>> = {
  ".xlsx": CANNED_SHEETS,
  ".pdf": CANNED_PAGES,
  ".docx": CANNED_PAGES,
  ".pptx": CANNED_PAGES,
};

function readableOf(stored: Stored) {
  const extension = extensionOf(stored.name);
  const object = getObject(stored.key);
  const canned = CANNED_ASSETS_BY_EXTENSION[extension];
  if (canned !== undefined) return canned;
  return object?.bytes.toString("utf8") ?? "";
}

/** `GET …/attachments/{id}/image`: the stored picture's bytes (core: inline, private, nosniff). */
export function getAttachmentImage(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (!stored) return;
  const object = getObject(stored.key);
  if (stored.status !== "ready" || !IMAGE_EXTENSIONS.has(extensionOf(stored.name)) || !object)
    return sendError(req, res, ErrorCode.ATTACHMENT_NOT_READY);
  res.writeHead(HTTP_OK, {
    "Content-Type": stored.mediaType,
    "Cache-Control": "private, max-age=60",
    "X-Content-Type-Options": "nosniff",
    "Content-Disposition": "inline",
  });
  res.end(object.bytes);
}

/** `GET …/attachments/{id}/content`: the extracted Markdown (names steer: `*large*` has none, `*truncated*` is cut). */
export function getAttachmentContent(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  conversationId: string,
  id: string,
) {
  const stored = found(req, res, orgId, conversationId, id);
  if (!stored) return;
  if (stored.status !== "ready") return sendError(req, res, ErrorCode.ATTACHMENT_NOT_READY);
  const indexed = stored.mode === "indexed" || stored.mode === "image";
  sendData(res, {
    mode: stored.mode,
    markdown: indexed ? null : readableOf(stored),
    pageCount: stored.pageCount ?? null,
    truncated: stored.name.includes("truncated"),
  });
}
