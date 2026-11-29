import type { ChatAttachment } from "@/lib/core/types";

export type { ChatAttachment, ChatAttachmentUpload, SavedToKb } from "@/lib/core/types";

const conversation = (orgId: string, conversationId: string) =>
  `/api/v1/orgs/${encodeURIComponent(orgId)}/conversations/${encodeURIComponent(conversationId)}/attachments`;

/** Core's attachment routes, all under the conversation (R1): core checks the owner and signs ragx's `cv` claim. */
export const ATTACHMENT_PATHS = {
  list: conversation,
  item: (orgId: string, conversationId: string, id: string) =>
    `${conversation(orgId, conversationId)}/${encodeURIComponent(id)}`,
  confirm: (orgId: string, conversationId: string, id: string) =>
    `${conversation(orgId, conversationId)}/${encodeURIComponent(id)}/confirm`,
  /** The stored picture's bytes, same origin through the `/api` proxy: a plain `<img src>` carries the session cookie. */
  image: (orgId: string, conversationId: string, id: string) =>
    `${conversation(orgId, conversationId)}/${encodeURIComponent(id)}/image`,
  /** The extracted text for the evidence panel: `{mode, markdown, pageCount, truncated}`. */
  content: (orgId: string, conversationId: string, id: string) =>
    `${conversation(orgId, conversationId)}/${encodeURIComponent(id)}/content`,
  saveToKb: (orgId: string, conversationId: string, id: string) =>
    `${conversation(orgId, conversationId)}/${encodeURIComponent(id)}/save-to-kb`,
} as const;

/** `GET …/content`: Markdown is null for a large (indexed) file; `truncated` when core cut a long file short. */
export type AttachmentContent = {
  mode: AttachmentMode;
  markdown: string | null;
  pageCount: number | null;
  truncated: boolean;
};

export type AttachmentStatus = ChatAttachment["status"];
export type AttachmentMode = NonNullable<ChatAttachment["mode"]>;

/** Ragx is still working on these; the chip polls until it leaves them. */
export const WORKING_STATUSES: ReadonlySet<AttachmentStatus> = new Set(["uploading", "processing"]);
