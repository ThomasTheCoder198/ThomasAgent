"use client";

import { useCallback, useId, useSyncExternalStore } from "react";
import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import { WIDGET_LINK_REL, type WidgetOf } from "./schema";
import { useConnectedToolkit } from "./useConnectedToolkit";

const SECOND_MS = 1000;
const SECONDS_PER_MINUTE = 60;
const TIME_DIGITS = 2;
const serverTime = () => null;

function useRemainingSeconds(expiresAt: string) {
  const expiry = Date.parse(expiresAt);
  const remaining = useCallback(() => Math.max(0, Math.ceil((expiry - Date.now()) / SECOND_MS)), [expiry]);
  const subscribe = useCallback(
    (notify: () => void) => {
      if (remaining() === 0) return () => {};
      const timer = window.setInterval(() => {
        notify();
        if (remaining() === 0) window.clearInterval(timer);
      }, SECOND_MS);
      return () => window.clearInterval(timer);
    },
    [remaining],
  );
  // A stable server snapshot keeps persisted messages hydration-safe; the link enables on hydration.
  return useSyncExternalStore(subscribe, remaining, serverTime);
}

export function ConnectWidget({ widget }: { widget: WidgetOf<"connect"> }) {
  const t = useTranslations("chat.widgets");
  const descriptionId = useId();
  const seconds = useRemainingSeconds(widget.expiresAt);
  const { connected, element } = useConnectedToolkit(widget.toolkit, widget.expiresAt);
  const expired = seconds === 0;
  const label = t("connect", { toolkit: widget.toolkit });
  const time =
    seconds === null
      ? ""
      : `${Math.floor(seconds / SECONDS_PER_MINUTE)}:${String(seconds % SECONDS_PER_MINUTE).padStart(TIME_DIGITS, "0")}`;
  if (connected)
    return (
      <p role="status" className="text-success text-sm break-words">
        {t("connected", { toolkit: widget.toolkit })}
      </p>
    );
  return (
    <div ref={element} className="flex min-w-0 flex-col items-start gap-2">
      {seconds !== null && !expired && widget.url ? (
        <Button asChild variant="outline" className="h-auto min-h-11 max-w-full py-2 whitespace-normal">
          <a
            href={widget.url}
            target="_blank"
            rel={WIDGET_LINK_REL}
            aria-describedby={descriptionId}
          >
            {label}
          </a>
        </Button>
      ) : (
        <Button
          variant="outline"
          disabled
          aria-describedby={descriptionId}
          className="h-auto min-h-11 max-w-full py-2 whitespace-normal"
        >
          {label}
        </Button>
      )}
      {expired ? (
        <p id={descriptionId} role="status" className="text-muted-foreground text-sm">
          {t("connectExpired")}
        </p>
      ) : (
        <p id={descriptionId} role="timer" aria-live="off" className="text-muted-foreground text-sm">
          {seconds !== null && t("connectExpires", { time })}
        </p>
      )}
    </div>
  );
}
