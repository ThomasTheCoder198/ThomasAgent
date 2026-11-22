"use client";

import { WifiOff } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect } from "react";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/features/shell/EmptyState";

/**
 * What a navigation shows when the network is gone (the worker's document fallback). Retry reloads the URL the user
 * asked for; coming back online retries by itself.
 */
export function OfflineNotice({ onRetry }: { onRetry: () => void }) {
  const t = useTranslations("offline");
  useEffect(() => {
    window.addEventListener("online", onRetry);
    return () => window.removeEventListener("online", onRetry);
  }, [onRetry]);
  return (
    <main className="grid min-h-dvh place-items-center">
      <EmptyState line="model" icon={WifiOff} title={t("title")} body={t("body")}>
        <Button onClick={onRetry} className="mt-3">
          {t("retry")}
        </Button>
      </EmptyState>
    </main>
  );
}
