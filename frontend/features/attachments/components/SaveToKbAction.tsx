"use client";

import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { createElement, useState } from "react";

import { DropdownMenuItem } from "@/components/ui/DropdownMenu";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";

import { saveAttachmentToKb } from "../api";
import type { ChatAttachment, SavedToKb } from "../contract";

/** A fresh copy starts its ingest as `pending`; any other status is the KB's existing file (sha256 dedup, R10). */
const NEW_COPY_STATUS = "pending";

const kbPath = (orgId: string, kbId: string) =>
  `/orgs/${encodeURIComponent(orgId)}/knowledge-bases/${encodeURIComponent(kbId)}`;

/**
 * Save to KB for the sent chips of one message: which saves are in flight and which landed this session. No confirm
 * dialog: it only adds. The toast names the KB and links to it; a file the KB already holds is an info toast.
 */
export function useSaveToKb(orgId: string) {
  const t = useTranslations("attachments.toast");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [pending, setPending] = useState<ReadonlySet<string>>(new Set());
  const [saved, setSaved] = useState<ReadonlySet<string>>(new Set());

  const toggle = (set: ReadonlySet<string>, id: string, on: boolean) => {
    const next = new Set(set);
    if (on) next.add(id);
    else next.delete(id);
    return next;
  };

  function announce(result: SavedToKb) {
    const link = createElement(
      Link,
      { href: kbPath(orgId, result.kbId), className: "underline" },
      t("openKb"),
    );
    const words = { file: result.fileName, kb: result.kbName };
    if (result.status === NEW_COPY_STATUS) notify.success(t("saved", words), link);
    else notify.info(t("alreadySaved", words), link);
  }

  async function save(attachment: ChatAttachment) {
    if (pending.has(attachment.id)) return;
    setPending((current) => toggle(current, attachment.id, true));
    try {
      announce(
        await saveAttachmentToKb({ orgId, conversationId: attachment.conversationId }, attachment.id, locale),
      );
      setSaved((current) => toggle(current, attachment.id, true));
    } catch (error) {
      notify.error(error);
    } finally {
      setPending((current) => toggle(current, attachment.id, false));
    }
  }

  return { save, isPending: (id: string) => pending.has(id), isSaved: (id: string) => saved.has(id) };
}

export type SaveToKb = ReturnType<typeof useSaveToKb>;

/** The chip menu's one item in M5: save the file into the conversation Agent's KB (no download: core has no route). */
export function SaveToKbAction({ attachment, saver }: { attachment: ChatAttachment; saver: SaveToKb }) {
  const t = useTranslations("attachments");
  const saved = saver.isSaved(attachment.id);
  return (
    <DropdownMenuItem
      disabled={saved || saver.isPending(attachment.id)}
      onSelect={() => void saver.save(attachment)}
    >
      {saved ? t("savedToKb") : t("saveToKb")}
    </DropdownMenuItem>
  );
}
