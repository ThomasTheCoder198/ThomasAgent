"use client";

import { useTranslations } from "next-intl";

import { useNotify } from "@/lib/useNotify";

/** Copies text and tells the operator; a refused clipboard (insecure origin, denied permission) is a problem toast. */
export function useCopy() {
  const t = useTranslations("mcpServer");
  const notify = useNotify();
  return async (text: string, done: string) => {
    try {
      await navigator.clipboard.writeText(text);
      notify.success(done);
    } catch {
      notify.problem(t("copyFailed"));
    }
  };
}
