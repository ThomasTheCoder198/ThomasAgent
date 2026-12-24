"use client";

import { useNotify } from "@/lib/useNotify";

/** Copies text and tells the operator; a refused clipboard (insecure origin, denied permission) is a problem toast. */
export function useCopyWithToast(failedMessage: string) {
  const notify = useNotify();
  return async (text: string, done: string) => {
    try {
      await navigator.clipboard.writeText(text);
      notify.success(done);
    } catch {
      notify.problem(failedMessage);
    }
  };
}
