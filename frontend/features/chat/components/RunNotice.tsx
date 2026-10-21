"use client";

import { RotateCcw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Locale } from "@/i18n/config";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";

import type { RunNotice as Notice } from "../run-notice";
import { OrbNote } from "./OrbNote";

type Props = { notice: Notice; onRetry: () => void };

function RequestId({ id }: { id: string | undefined }) {
  const t = useTranslations("common");
  if (!id) return null;
  return (
    <span className="text-muted-foreground text-[0.8125rem]">
      {t("requestIdLabel")}: <span className="tabular">{id}</span>
    </span>
  );
}

function Retry({ onRetry }: { onRetry: () => void }) {
  const t = useTranslations("chat");
  return (
    <Button variant="outline" onClick={onRetry}>
      <RotateCcw aria-hidden />
      {t("regenerate")}
    </Button>
  );
}

function failureTitle(code: ErrorCode | undefined, locale: Locale, fallback: string) {
  return code ? errorDefinitions[code].message[locale] : fallback;
}

/**
 * What the thread says about a run that did not end in an answer here: stopped partway (W7), failed (2b-5 I2/I3, the
 * catalog message plus the request id), or still running in another tab, which the session polls until it ends.
 */
export function RunNotice({ notice, onRetry }: Props) {
  const t = useTranslations("chat");
  const locale = useLocale() as Locale;
  if (notice.kind === "elsewhere") {
    return (
      <OrbNote state="solving" size={20} live className="mb-8">
        <span className="text-foreground font-medium">{t("runningElsewhereTitle")}</span>
        <span className="ml-2">{t("runningElsewhereBody")}</span>
      </OrbNote>
    );
  }
  if (notice.kind === "stopped") {
    return (
      <div role="status" className="mb-8 flex flex-wrap items-center gap-x-4 gap-y-2">
        <p className="text-sm font-medium">{t("stoppedTitle")}</p>
        <RequestId id={notice.requestId} />
        <Retry onRetry={onRetry} />
      </div>
    );
  }
  const raw = notice.kind === "failed" ? notice.code : notice.error.code;
  // A dropped connection has no catalog message that explains the thread: keep the plain sentence for it.
  const code = raw === ErrorCode.CLIENT_NETWORK_ERROR ? undefined : raw;
  const requestId = notice.kind === "failed" ? notice.requestId : notice.error.requestId;
  const fallback = notice.kind === "stream" ? t("streamFailed") : t("failedTitle");
  return (
    <div className="mb-8 flex flex-wrap items-center gap-x-4 gap-y-2">
      <InlineAlert title={failureTitle(code, locale, fallback)}>
        <RequestId id={requestId} />
      </InlineAlert>
      <Retry onRetry={onRetry} />
    </div>
  );
}
