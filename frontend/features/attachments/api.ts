import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage, apiFetchStatus } from "@/lib/api/client";
import type { ChatAttachmentInput } from "@/lib/core/types";
import { cursorPath } from "@/lib/pagination";

import {
  ATTACHMENT_PATHS,
  type AttachmentContent,
  type ChatAttachment,
  type ChatAttachmentUpload,
  type SavedToKb,
} from "./contract";
import { ATTACHMENT_MAX_PER_CONVERSATION } from "./upload-rules";

type Target = { orgId: string; conversationId: string };

/** Core reserves the attachment (limits, owner) and hands back a presigned POST to ragx storage. */
export function presignAttachment(
  { orgId, conversationId }: Target,
  file: File,
  locale: Locale,
  signal?: AbortSignal,
): Promise<ChatAttachmentUpload> {
  const body: ChatAttachmentInput = { name: file.name, sizeBytes: file.size };
  return apiFetch<ChatAttachmentUpload>(ATTACHMENT_PATHS.list(orgId, conversationId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
    signal,
  });
}

/** The bytes are in storage: ragx starts reading the file. */
export function confirmAttachment(
  { orgId, conversationId }: Target,
  id: string,
  locale: Locale,
  signal?: AbortSignal,
) {
  return apiFetch<ChatAttachment>(ATTACHMENT_PATHS.confirm(orgId, conversationId, id), {
    method: "POST",
    locale,
    signal,
  });
}

export function getAttachment(
  { orgId, conversationId }: Target,
  id: string,
  locale: Locale,
  signal?: AbortSignal,
) {
  return apiFetch<ChatAttachment>(ATTACHMENT_PATHS.item(orgId, conversationId, id), { locale, signal });
}

export function getAttachmentContent(
  { orgId, conversationId }: Target,
  id: string,
  locale: Locale,
  signal?: AbortSignal,
) {
  return apiFetch<AttachmentContent>(ATTACHMENT_PATHS.content(orgId, conversationId, id), { locale, signal });
}

export async function deleteAttachment({ orgId, conversationId }: Target, id: string, locale: Locale) {
  await apiFetch<undefined>(ATTACHMENT_PATHS.item(orgId, conversationId, id), { method: "DELETE", locale });
}

/** One page holds them all: core caps a conversation at `maxPerConversation`, the largest page it serves. */
export async function listAttachments(
  { orgId, conversationId }: Target,
  locale: Locale,
  signal?: AbortSignal,
) {
  const path = cursorPath(
    ATTACHMENT_PATHS.list(orgId, conversationId),
    null,
    ATTACHMENT_MAX_PER_CONVERSATION,
  );
  const { data } = await apiFetchPage<ChatAttachment[]>(path, { locale, signal });
  return data;
}

/** Copies the file into the conversation Agent's KB (R10); 202 with the KB file it became (or already was). */
export async function saveAttachmentToKb({ orgId, conversationId }: Target, id: string, locale: Locale) {
  const { data } = await apiFetchStatus<SavedToKb>(ATTACHMENT_PATHS.saveToKb(orgId, conversationId, id), {
    method: "POST",
    locale,
  });
  return data;
}

/** The `<img src>` of a ready image attachment (core's image route); building it makes no request. */
export const attachmentImageUrl = ({ orgId, conversationId }: Target, id: string) =>
  ATTACHMENT_PATHS.image(orgId, conversationId, id);
