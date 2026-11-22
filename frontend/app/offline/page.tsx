"use client";

import { useCallback } from "react";

import { OfflineNotice } from "@/features/pwa/OfflineNotice";

/** Public (outside the proxy's session check) and precached by the service worker at install. */
export default function OfflinePage() {
  const retry = useCallback(() => window.location.reload(), []);
  return <OfflineNotice onRetry={retry} />;
}
