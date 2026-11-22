"use client";

import { SerwistProvider } from "@serwist/turbopack/react";
import { useEffect, type ReactNode } from "react";

import { SW_URL, serviceWorkerEnabled } from "./registration";

/**
 * A production build and `next dev` can share an origin (both default to :3000). Not registering in dev is not enough:
 * a worker the production build installed would keep serving cached `/_next/static` files to dev, so dev removes it.
 */
function useUnregisterWhenDisabled(disabled: boolean) {
  useEffect(() => {
    if (!disabled || !("serviceWorker" in navigator)) return;
    void navigator.serviceWorker.getRegistrations().then((registrations) => {
      for (const registration of registrations) void registration.unregister();
    });
  }, [disabled]);
}

/**
 * Registers the service worker in production builds. `cacheOnNavigation` is off because it would ask the worker to
 * cache every signed-in page the user opens; `reloadOnOnline` is off because a reload would drop a composer draft
 * (the offline page retries by itself instead).
 */
export function PwaProvider({ children }: { children: ReactNode }) {
  const disabled = !serviceWorkerEnabled(process.env.NODE_ENV);
  useUnregisterWhenDisabled(disabled);
  return (
    <SerwistProvider swUrl={SW_URL} disable={disabled} cacheOnNavigation={false} reloadOnOnline={false}>
      {children}
    </SerwistProvider>
  );
}
