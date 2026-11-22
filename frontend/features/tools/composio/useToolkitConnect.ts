"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import type { Dispatch, MutableRefObject, SetStateAction } from "react";
import { useLocale, useTranslations } from "next-intl";

import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { connectToolkit } from "./api";
import { COMPOSIO_POPUP_FEATURES, COMPOSIO_POPUP_NAME } from "./constants";
import type { ComposioToolkitStatus } from "./types";
import { watchToolkitStatus } from "./toolkit_status_watcher";
import { withdrawIfUnconnected, withdrawToolkit } from "./toolkit_withdraw";

/** One Connect in flight: the toolkit, and the link to offer when the browser blocked the popup. */
export type PendingConnect = { slug: string; fallbackUrl?: string };

type Options = {
  orgId: string;
  /** Called with a toolkit's new state once it is connected or enabled. */
  onChanged: (slug: string, status: ComposioToolkitStatus) => void;
};

type ConnectOptions = {
  orgId: string;
  locale: Locale;
  onChangedRef: MutableRefObject<Options["onChanged"]>;
  setPending: Dispatch<SetStateAction<PendingConnect | null>>;
  stopRef: MutableRefObject<() => void>;
  popupRef: MutableRefObject<Window | null>;
  slugRef: MutableRefObject<string | null>;
};

function useConnectAction(options: ConnectOptions) {
  const { orgId, locale, onChangedRef, setPending, stopRef, popupRef, slugRef } = options;
  const t = useTranslations("composio");
  const notify = useNotify();
  return useCallback(
    async (slug: string, requiresAuthorization: boolean, initial: ComposioToolkitStatus) => {
      stopRef.current();
      const popup = requiresAuthorization
        ? window.open("about:blank", COMPOSIO_POPUP_NAME, COMPOSIO_POPUP_FEATURES)
        : null;
      popupRef.current = popup;
      setPending({ slug });
      slugRef.current = slug;
      try {
        const result = await connectToolkit(orgId, slug, locale);
        if (!result.url) {
          popup?.close();
          popupRef.current = null;
          setPending(null);
          onChangedRef.current(slug, { state: result.state ?? "enabled" });
          notify.success(t("enabledToast"));
          return;
        }
        if (popup && !popup.closed) popup.location.href = result.url;
        else setPending({ slug, fallbackUrl: result.url });
        stopRef.current = watchToolkitStatus({
          orgId,
          locale,
          slug,
          popup,
          initial,
          onChanged: (changedSlug, status) => onChangedRef.current(changedSlug, status),
          onConnected: () => notify.success(t("connectedToast")),
          onAbandoned: () => withdrawToolkit(orgId, slug, locale),
          onFinished: () => {
            setPending(null);
            if (popupRef.current === popup) popupRef.current = null;
            slugRef.current = null;
          },
        });
      } catch (error) {
        popup?.close();
        popupRef.current = null;
        setPending(null);
        notify.error(error);
      }
    },
    [locale, notify, onChangedRef, orgId, popupRef, setPending, slugRef, stopRef, t],
  );
}

/** Account-based toolkits authorize in a popup; no-auth toolkits simply enable in the org session. */
export function useToolkitConnect({ orgId, onChanged }: Options) {
  const locale = useLocale() as Locale;
  const [pending, setPending] = useState<PendingConnect | null>(null);
  const stopRef = useRef<() => void>(() => {});
  const popupRef = useRef<Window | null>(null);
  const slugRef = useRef<string | null>(null);
  const onChangedRef = useRef(onChanged);
  useEffect(() => {
    onChangedRef.current = onChanged;
  });
  useEffect(() => () => stopRef.current(), []);

  const connect = useConnectAction({ orgId, locale, onChangedRef, setPending, stopRef, popupRef, slugRef });
  const cancel = useCallback(() => {
    const slug = slugRef.current;
    slugRef.current = null;
    stopRef.current();
    popupRef.current?.close();
    popupRef.current = null;
    setPending(null);
    if (!slug) return;
    void withdrawIfUnconnected(orgId, slug, locale).then(() =>
      onChangedRef.current(slug, { state: "available" }),
    );
  }, [locale, orgId]);
  return { pending, connect, cancel };
}
