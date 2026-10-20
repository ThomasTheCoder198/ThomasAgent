"use client";

import { useLocale } from "next-intl";
import { useEffect, useState } from "react";

import type { Locale } from "@/i18n/config";
import type { FilePreview } from "@/lib/ragx/types";

import { loadPreview } from "./preview";

export type PreviewState =
  { status: "loading" } | { status: "ready"; preview: FilePreview } | { status: "error"; error: unknown };

/** The consumer is keyed by file and version, avoiding a flash of the previous preview. */
export function useFilePreview(
  orgId: string,
  kbId: string,
  fileId: string,
  fileVersion: number | undefined,
): PreviewState {
  const locale = useLocale() as Locale;
  const [state, setState] = useState<PreviewState>({ status: "loading" });
  useEffect(() => {
    let live = true;
    loadPreview(orgId, kbId, fileId, fileVersion, locale)
      .then((preview) => live && setState({ status: "ready", preview }))
      .catch((error: unknown) => live && setState({ status: "error", error }));
    // The cached promise may still be used by another citation, so unmount does not abort it.
    return () => {
      live = false;
    };
  }, [orgId, kbId, fileId, fileVersion, locale]);
  return state;
}
