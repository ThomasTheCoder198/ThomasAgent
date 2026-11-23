"use client";

import { useEffect } from "react";

import { GOOGLE_CONNECTED_MESSAGE, type GoogleConnectedMessage } from "../contract";

/** Tells the window that opened this one (same origin only) how the Google consent ended, then closes this window. */
export function GoogleConnectedNotice({ status, code }: { status: string; code?: string }) {
  useEffect(() => {
    const message: GoogleConnectedMessage = { type: GOOGLE_CONNECTED_MESSAGE, status, code };
    window.opener?.postMessage(message, window.location.origin);
    // A window the page did not open cannot be closed by script; the text stands alone then.
    window.close();
  }, [status, code]);
  return null;
}
