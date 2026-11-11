"use client";

import { useEffect } from "react";

import { COMPOSIO_CONNECTED_MESSAGE } from "./constants";

/** Tells the window that opened this one (same origin only) to re-read the toolkit, then closes this window. */
export function ConnectedNotice() {
  useEffect(() => {
    window.opener?.postMessage({ type: COMPOSIO_CONNECTED_MESSAGE }, window.location.origin);
    // A window the page did not open cannot be closed by script; the text above then stands alone.
    window.close();
  }, []);
  return null;
}
