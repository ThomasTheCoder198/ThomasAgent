"use client";

import { Copy, KeyRound } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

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
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { Locale } from "@/i18n/config";
import type { Widget } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { useCan } from "@/lib/permissions/useCan";
import { rotateWidgetKey } from "../api";

type Props = {
  orgId: string;
  agentId: string;
  snippet: string;
  /** The settings on screen may not be saved: the snippet only works for what core holds. */
  live: boolean;
  onRotated: (next: Widget) => void;
  index: number;
};

/** The one-line script tag and the key rotation, which strands every embed that still carries the old key. */
export function EmbedSection({ orgId, agentId, snippet, live, onRotated, index }: Props) {
  const t = useTranslations("widget");
  const tk = useTranslations("kb");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [confirming, setConfirming] = useState(false);
  const canRotate = useCan("widget.update");
  const [rotating, setRotating] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(snippet);
      notify.success(t("embedCopied"));
    } catch {
      notify.problem(t("embedCopyFailed"));
    }
  }

  async function rotate() {
    setRotating(true);
    try {
      onRotated(await rotateWidgetKey(orgId, agentId, locale));
      notify.success(t("rotated"));
      setConfirming(false);
    } catch (err) {
      notify.error(err);
    } finally {
      setRotating(false);
    }
  }

  return (
    <SettingsSection index={index} title={t("embedTitle")} hint={t("embedHint")}>
      <div className="flex max-w-2xl flex-col gap-3">
        <pre className="bg-card border-border tabular text-caption overflow-x-auto rounded-md border p-3 leading-relaxed break-all whitespace-pre-wrap">
          <code>{snippet}</code>
        </pre>
        {!live && <p className="text-muted-foreground text-caption">{t("embedOff")}</p>}
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => void copy()}>
            <Copy aria-hidden />
            {t("embedCopy")}
          </Button>
          {canRotate && (
            <Button variant="ghost" onClick={() => setConfirming(true)}>
              <KeyRound aria-hidden />
              {t("rotate")}
            </Button>
          )}
        </div>
      </div>
      <AlertDialog open={confirming} onOpenChange={(open) => !rotating && setConfirming(open)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("rotateConfirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("rotateConfirmBody")}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel variant="ghost">{tk("cancel")}</AlertDialogCancel>
            {/* A plain Button, not AlertDialogAction: the dialog stays open while the request runs or fails. */}
            <Button variant="destructive" pending={rotating} onClick={() => void rotate()}>
              {t("rotateConfirmAction")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </SettingsSection>
  );
}
