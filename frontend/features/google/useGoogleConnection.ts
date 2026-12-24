"use client";

import { useLocale, useTranslations } from "next-intl";
import { useCallback, useEffect, useRef, useState } from "react";

import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { isErrorCode } from "@/lib/errors/is-error-code";
import { useNotify } from "@/lib/useNotify";

import { disconnectGoogle, fetchGoogleConnection, startGoogleAuth } from "./api";
import {
  GOOGLE_CONNECTED_MESSAGE,
  GOOGLE_CONNECTED_STATUS,
  GOOGLE_POPUP_FEATURES,
  GOOGLE_POPUP_NAME,
  GOOGLE_POPUP_WATCH_MS,
  type GoogleConnectedMessage,
  type GoogleConnection,
} from "./contract";

type ConnectionState =
  | { status: "loading" }
  | { status: "error"; error: unknown }
  | { status: "ready"; connection: GoogleConnection };

const isConnectedMessage = (data: unknown): data is GoogleConnectedMessage =>
  typeof data === "object" && data !== null && (data as { type?: unknown }).type === GOOGLE_CONNECTED_MESSAGE;

/** The callback's failure, as the catalog error its code names (`GOOGLE_OAUTH_FAILED` when unknown). */
function callbackError(code: string | undefined, locale: Locale): ApiError {
  const known = code && isErrorCode(code) ? code : ErrorCode.GOOGLE_OAUTH_FAILED;
  const spec = errorDefinitions[known];
  return new ApiError(known, spec.message[locale], spec.httpStatus);
}

function useConnectionState(orgId: string, locale: Locale) {
  const [state, setState] = useState<ConnectionState>({ status: "loading" });
  const [version, setVersion] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    fetchGoogleConnection(orgId, locale, controller.signal).then(
      (connection) => setState({ status: "ready", connection }),
      (error: unknown) => {
        if (!controller.signal.aborted) setState({ status: "error", error });
      },
    );
    return () => controller.abort();
  }, [orgId, locale, version]);
  const reload = useCallback(() => {
    setState({ status: "loading" });
    setVersion((v) => v + 1);
  }, []);
  return { state, setState, reload };
}

/** The fallback link opens a tab without an opener to post to: coming back to this tab reads the connection again. */
function useReloadOnReturn(fallbackUrl: string | undefined, reload: () => void) {
  useEffect(() => {
    if (!fallbackUrl) return;
    window.addEventListener("focus", reload);
    return () => window.removeEventListener("focus", reload);
  }, [fallbackUrl, reload]);
}

/**
 * The popup flow: it opens synchronously on the click (`about:blank`, so no blocker fires), then goes to Google's
 * consent URL. The `/google/connected` page posts back and closes; a blocked popup leaves a fallback link instead.
 */
function usePopupConnect(orgId: string, locale: Locale, reload: () => void) {
  const t = useTranslations("google.toast");
  const notify = useNotify();
  const [connecting, setConnecting] = useState(false);
  const [fallbackUrl, setFallbackUrl] = useState<string | undefined>(undefined);
  const watch = useRef<ReturnType<typeof setInterval> | undefined>(undefined);
  const settle = useCallback(() => {
    clearInterval(watch.current);
    setConnecting(false);
  }, []);

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin || !isConnectedMessage(event.data)) return;
      settle();
      setFallbackUrl(undefined);
      if (event.data.status !== GOOGLE_CONNECTED_STATUS)
        return void notify.error(callbackError(event.data.code, locale));
      notify.success(t("connected"));
      reload();
    };
    window.addEventListener("message", onMessage);
    return () => {
      window.removeEventListener("message", onMessage);
      clearInterval(watch.current);
    };
  }, [locale, notify, reload, settle, t]);

  useReloadOnReturn(fallbackUrl, reload);

  async function connect() {
    const popup = window.open("about:blank", GOOGLE_POPUP_NAME, GOOGLE_POPUP_FEATURES);
    setConnecting(true);
    setFallbackUrl(undefined);
    try {
      const { authorizationUrl } = await startGoogleAuth(orgId, locale);
      if (!popup || popup.closed) {
        settle();
        setFallbackUrl(authorizationUrl);
        return;
      }
      popup.location.href = authorizationUrl;
      clearInterval(watch.current);
      // Closing the popup without finishing ends the wait; the message, when it comes, ends it first.
      watch.current = setInterval(() => popup.closed && settle(), GOOGLE_POPUP_WATCH_MS);
    } catch (error) {
      popup?.close();
      settle();
      notify.error(error);
    }
  }

  return { connect, connecting, fallbackUrl };
}

/**
 * The org's Google connection (one per org, R11): its state, the popup connect, and disconnect. `onConnected` runs
 * when a connect finishes, for what depends on the connection (a KB's sources leave `auth_required`).
 */
export function useGoogleConnection(orgId: string, { onConnected }: { onConnected?: () => void } = {}) {
  const locale = useLocale() as Locale;
  const { state, setState, reload } = useConnectionState(orgId, locale);
  const onConnectedRef = useRef(onConnected);
  useEffect(() => {
    onConnectedRef.current = onConnected;
  });
  const afterConnect = useCallback(() => {
    reload();
    onConnectedRef.current?.();
  }, [reload]);
  const popup = usePopupConnect(orgId, locale, afterConnect);

  async function disconnect() {
    // The confirmation dialog reports the outcome (success toast, or the catalog error and the dialog stays).
    await disconnectGoogle(orgId, locale);
    if (state.status === "ready")
      setState({
        status: "ready",
        connection: { ...state.connection, status: "none", email: null, connectedAt: null },
      });
  }

  return { state, reload, ...popup, disconnect };
}

export type GoogleConnectionApi = ReturnType<typeof useGoogleConnection>;
