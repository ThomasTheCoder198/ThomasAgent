"use client";

import { HardDrive } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import Link from "next/link";
import { createElement, useState } from "react";

import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { addKbSource, fetchPickerConfig } from "../api";
import { connectorsHref } from "@/features/knowledge-bases/tabs";

import type { KbSource } from "../contract";
import { loadPicker, openPicker } from "../useGooglePicker";

const RECONNECT_CODES: ReadonlySet<string> = new Set([
  ErrorCode.GOOGLE_AUTH_REQUIRED,
  ErrorCode.GOOGLE_NOT_CONNECTED,
]);

/** The words a refused add gets: the plain ones this surface owns, else the catalog's. */
function useAddRefusal(orgId: string) {
  const t = useTranslations("google");
  const notify = useNotify();
  return (error: unknown) => {
    const code = error instanceof ApiError ? error.code : undefined;
    if (code === ErrorCode.GOOGLE_FILE_NOT_SUPPORTED) return notify.problem(t("toast.notSupported"));
    if (code === ErrorCode.KB_SOURCE_CONFLICT) return notify.problem(t("toast.conflict"));
    if (code && RECONNECT_CODES.has(code))
      return notify.problem(
        t("toast.reconnectHint"),
        createElement(
          Link,
          { href: connectorsHref(orgId), className: "underline" },
          t("sources.openConnectors"),
        ),
      );
    return notify.error(error);
  };
}

/**
 * Add from Google: fetch a short-lived Picker token, load Google's Picker once per page, let the user pick one Doc
 * or Sheet, then link it. Closing the Picker without a pick is silent.
 */
export function AddGoogleSourceButton({
  orgId,
  kbId,
  disabled,
  describedBy,
  onAdded,
}: {
  orgId: string;
  kbId: string;
  disabled: boolean;
  describedBy?: string;
  onAdded: (source: KbSource) => void;
}) {
  const t = useTranslations("google");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const refused = useAddRefusal(orgId);
  const [opening, setOpening] = useState(false);

  async function pickAndAdd() {
    setOpening(true);
    try {
      const config = await fetchPickerConfig(orgId, locale);
      const picker = await loadPicker().catch(() => undefined);
      if (!picker) {
        notify.problem(t("toast.pickerFailed"), t("toast.pickerFailedDetail"));
        return;
      }
      const driveFileId = await openPicker(picker, config, locale);
      if (!driveFileId) return;
      const source = await addKbSource(orgId, kbId, driveFileId, locale);
      onAdded(source);
      notify.success(t("toast.linked", { name: source.name }));
    } catch (error) {
      refused(error);
    } finally {
      setOpening(false);
    }
  }

  return (
    <Button
      variant="secondary"
      className="max-md:w-full"
      disabled={disabled}
      pending={opening}
      aria-describedby={describedBy}
      onClick={() => void pickAndAdd()}
    >
      {!opening && <HardDrive aria-hidden />}
      {opening ? t("sources.opening") : t("sources.add")}
    </Button>
  );
}
