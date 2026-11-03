"use client";

import { useContext, useEffect, useRef, useState } from "react";
import { useLocale } from "next-intl";
import type { Locale } from "@/i18n/config";
import { listComposioAccounts } from "@/features/tools/composio/api";
import { ChatOrgContext } from "../ChatOrgContext";

export const CONNECT_ACCOUNT_POLL_INTERVAL_MS = 5_000;
const ACTIVE_ACCOUNT_STATUS = "ACTIVE";

type AccountWatch = {
  orgId: string;
  locale: Locale;
  toolkit: string;
  expiry: number;
  onConnected: () => void;
};

function accountReader({ orgId, locale, toolkit, expiry, onConnected }: AccountWatch) {
  let disposed = false,
    inFlight = false,
    connected = false;
  const available = (mount: boolean) => mount || Date.now() < expiry;
  return {
    stop: () => {
      disposed = true;
    },
    check: async (mount = false) => {
      if (disposed || inFlight || connected) return;
      if (!available(mount)) return;
      inFlight = true;
      try {
        const accounts = await listComposioAccounts(orgId, locale);
        const found = accounts.some(
          (account) => account.toolkit === toolkit && account.status === ACTIVE_ACCOUNT_STATUS,
        );
        if (!disposed && found && available(mount)) {
          connected = true;
          onConnected();
        }
      } catch {
        // A background read must not claim connection or disable a still-valid link; the next visible check retries.
      } finally {
        inFlight = false;
      }
    },
  };
}

function watchAccounts(element: HTMLDivElement | null, options: AccountWatch) {
  let inView = false;
  let timer: ReturnType<typeof setInterval> | undefined;
  const stopTimer = () => {
    clearInterval(timer);
    timer = undefined;
  };
  const reader = accountReader({
    ...options,
    onConnected: () => {
      stopTimer();
      options.onConnected();
    },
  });
  const refresh = () => {
    stopTimer();
    if (!inView || document.visibilityState !== "visible" || Date.now() >= options.expiry) return;
    void reader.check();
    timer = setInterval(() => void reader.check(), CONNECT_ACCOUNT_POLL_INTERVAL_MS);
  };
  // Stored widgets get one live account read even when their original capability has expired.
  void reader.check(true);
  const observer = new IntersectionObserver(([entry]) => {
    inView = entry?.isIntersecting ?? false;
    refresh();
  });
  if (element) observer.observe(element);
  window.addEventListener("focus", refresh);
  document.addEventListener("visibilitychange", refresh);
  const expiryTimer = setTimeout(stopTimer, Math.max(0, options.expiry - Date.now()));
  return () => {
    reader.stop();
    stopTimer();
    clearTimeout(expiryTimer);
    observer.disconnect();
    window.removeEventListener("focus", refresh);
    document.removeEventListener("visibilitychange", refresh);
  };
}

export function useConnectedToolkit(toolkit: string, expiresAt: string) {
  const orgId = useContext(ChatOrgContext);
  const locale = useLocale() as Locale;
  const element = useRef<HTMLDivElement>(null);
  const identity = `${orgId}/${toolkit}`;
  const [connectedIdentity, setConnectedIdentity] = useState<string>();
  const connected = connectedIdentity === identity;
  useEffect(() => {
    if (!orgId || connected) return;
    return watchAccounts(element.current, {
      orgId,
      locale,
      toolkit,
      expiry: Date.parse(expiresAt),
      onConnected: () => setConnectedIdentity(identity),
    });
  }, [orgId, locale, toolkit, expiresAt, identity, connected]);

  return { connected, element };
}
