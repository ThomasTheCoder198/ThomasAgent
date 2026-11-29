"use client";

import { useTranslations } from "next-intl";
import { useContext } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { ChatOrgContext } from "@/features/chat/ChatOrgContext";
import { cn } from "@/lib/cn";

import { attachmentImageUrl } from "../api";
import { AttachmentPreviewContext, sentTarget } from "../preview";
import type { ChatAttachment } from "../contract";
import { attachmentIdOf } from "../upload-rules";
import type { ConversationAttachments, SentAttachmentStatus } from "../useConversationAttachments";
import { AttachmentChip, ChipBody, chipFrame, typeIcon, useReadyText } from "./AttachmentChip";
import { ImageThumb } from "./ImageThumb";
import { SaveToKbAction, useSaveToKb, type SaveToKb } from "./SaveToKbAction";

/** A file part of a stored user message: `{type:"file", mediaType, filename, url:"attachment:<id>"}` (R7). */
export type SentFile = { id: string; name: string };

export function sentFiles(parts: readonly { type: string; url?: string; filename?: string }[]): SentFile[] {
  return parts.flatMap((part) => {
    const id = part.type === "file" && part.url ? attachmentIdOf(part.url) : undefined;
    return id ? [{ id, name: part.filename ?? id }] : [];
  });
}

function useStateText() {
  const t = useTranslations("attachments.state");
  const readyText = useReadyText();
  return (status: SentAttachmentStatus) => {
    if (status === "expired") return t("expired");
    if (status === "unknown") return t("unknown");
    if (status === "loading") return "";
    if (status.status === "processing" || status.status === "uploading") return t("processing");
    if (status.status === "failed") return t("unknown");
    return readyText(status);
  };
}

/** A ready chip: the whole tag is a menu trigger (button semantics) with View and Save to KB. */
function ReadyChip({ file, record, saver }: { file: SentFile; record: ChatAttachment; saver: SaveToKb }) {
  const t = useTranslations("attachments");
  const stateText = useStateText();
  const orgId = useContext(ChatOrgContext) ?? "";
  const openPreview = useContext(AttachmentPreviewContext);
  const pending = saver.isPending(record.id);
  // Only a ready picture asks core for its bytes; an expired or unread one never does.
  const pictureUrl =
    record.mode === "image"
      ? attachmentImageUrl({ orgId, conversationId: record.conversationId }, record.id)
      : undefined;
  return (
    <div role="listitem" className="min-w-0">
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t("menu", { name: file.name })}
          className={cn(
            chipFrame(),
            "hover:bg-accent focus-visible:ring-halo pr-2 outline-none focus-visible:ring-[3px]",
          )}
        >
          <ChipBody
            name={file.name}
            sizeBytes={record.sizeBytes}
            pending={pending}
            thumb={
              pictureUrl && <ImageThumb src={pictureUrl} name={file.name} fallback={typeIcon(file.name)} />
            }
            state={pending ? t("state.saving") : stateText(record)}
          />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {openPreview && (
            <DropdownMenuItem onSelect={() => openPreview(sentTarget(record))}>{t("view")}</DropdownMenuItem>
          )}
          <SaveToKbAction attachment={record} saver={saver} />
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/** Anything but a ready file is a quiet read-only tag. */
function SentChip({
  file,
  status,
  saver,
}: {
  file: SentFile;
  status: SentAttachmentStatus;
  saver: SaveToKb;
}) {
  const stateText = useStateText();
  const record: ChatAttachment | undefined = typeof status === "object" ? status : undefined;
  if (record?.status === "ready") return <ReadyChip file={file} record={record} saver={saver} />;
  const tone = status === "expired" ? "expired" : "default";
  return (
    <AttachmentChip role="listitem" tone={tone} className="pr-2">
      <ChipBody name={file.name} sizeBytes={record?.sizeBytes} tone={tone} state={stateText(status)} />
    </AttachmentChip>
  );
}

/** The files of a sent message, right-aligned above its bubble, in the order sent. */
export function MessageAttachments({
  files,
  attachments,
}: {
  files: readonly SentFile[];
  attachments: ConversationAttachments;
}) {
  const t = useTranslations("attachments");
  const orgId = useContext(ChatOrgContext) ?? "";
  const saver = useSaveToKb(orgId);
  if (files.length === 0) return null;
  return (
    <div role="list" aria-label={t("trayLabel")} className="mb-2 flex flex-wrap justify-end gap-2">
      {files.map((file) => (
        <SentChip key={file.id} file={file} status={attachments.statusOf(file.id)} saver={saver} />
      ))}
    </div>
  );
}
