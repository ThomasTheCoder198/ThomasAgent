"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type RefObject } from "react";

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import type { McpKey } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { revokeMcpKey } from "../api";

type Props = {
  orgId: string;
  agentId: string;
  mcpKey: McpKey;
  onClose: () => void;
  onRevoked: (key: McpKey) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
};

/** Revoking names its consequence; the dialog stays open while the request runs or fails. */
export function RevokeKeyDialog({ orgId, agentId, mcpKey, onClose, onRevoked, returnFocusRef }: Props) {
  const t = useTranslations("mcpServer.revokeDialog");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [pending, setPending] = useState(false);

  async function revoke() {
    setPending(true);
    try {
      onRevoked(await revokeMcpKey(orgId, agentId, mcpKey.id, locale));
      notify.success(t("done"));
      onClose();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
    }
  }

  return (
    <AlertDialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <AlertDialogContent returnFocusRef={returnFocusRef}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("title", { name: mcpKey.name })}</AlertDialogTitle>
          <AlertDialogDescription>{t("body")}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel variant="ghost" disabled={pending}>
            {common("cancel")}
          </AlertDialogCancel>
          {/* A plain Button, not AlertDialogAction: the dialog stays open while the request runs or fails. */}
          <Button variant="destructive" pending={pending} onClick={() => void revoke()}>
            {t("action")}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
