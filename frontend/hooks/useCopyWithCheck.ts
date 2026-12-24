"use client";

import { useEffect, useRef, useState } from "react";

import { useNotify } from "@/lib/useNotify";

const COPIED_RESET_MS = 1600;

/** For a Copy button that turns into a check for a moment; a refused clipboard is toasted from its error. */
export function useCopyWithCheck() {
  const notify = useNotify();
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
    } catch (err) {
      notify.error(err);
      return;
    }
    setCopied(true);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(false), COPIED_RESET_MS);
  }

  return { copied, copy };
}
