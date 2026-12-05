"use client";

import { RotateCcw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import Link from "next/link";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { BUDGET_SETTINGS_HREF } from "@/features/budget/contract";
import { useRunCap } from "@/features/budget/useRunCap";
import type { Locale } from "@/i18n/config";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { formatCost } from "@/lib/format";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import type { RunNotice as Notice } from "../run-notice";
import { OrbNote } from "./OrbNote";

/** `onRetry` is absent in a conversation the viewer cannot write to: the notice then offers no retry. */
type Props = { notice: Notice; onRetry?: () => void };

function RequestId({ id }: { id: string | undefined }) {
  const t = useTranslations("common");
  if (!id) return null;
  return (
    <span className="text-muted-foreground text-caption">
      {t("requestIdLabel")}: <span className="tabular">{id}</span>
    </span>
  );
}

function Retry({ onRetry }: { onRetry: (() => void) | undefined }) {
  const t = useTranslations("chat");
  if (!onRetry) return null;
  return (
    <Button variant="outline" onClick={onRetry}>
      <RotateCcw aria-hidden />
      {t("regenerate")}
    </Button>
  );
}

/**
 * D2: the run ended at its per-run cap. Its last model step may have produced only tool calls, so the message can
 * hold tool results and sources and no answer text; the notice says so, and offers the retry and the cap's setting.
 */
function RunCapNotice({
  requestId,
  onRetry,
}: {
  requestId: string | undefined;
  onRetry: (() => void) | undefined;
}) {
  const t = useTranslations("budget");
  const locale = useLocale() as Locale;
  const cap = useRunCap();
  // The per-run cap is a platform setting: only the admin gets the link to it (D12).
  const isAdmin = useIsPlatformAdmin();
  return (
    <div className="mb-8 flex flex-col gap-3">
      <InlineAlert
        title={cap === undefined ? t("runStoppedNoCap") : t("runStopped", { cap: formatCost(cap, locale) })}
      >
        <p className="text-muted-foreground max-w-lede mt-0.5">{t("runStoppedBody")}</p>
      </InlineAlert>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Retry onRetry={onRetry} />
        {isAdmin && (
          <Button asChild variant="outline">
            <Link href={BUDGET_SETTINGS_HREF}>{t("openSettings")}</Link>
          </Button>
        )}
        <RequestId id={requestId} />
      </div>
    </div>
  );
}

function failureTitle(code: ErrorCode | undefined, locale: Locale, fallback: string) {
  return code ? errorDefinitions[code].message[locale] : fallback;
}

/**
 * What the thread says about a run that did not end in an answer here: stopped partway (W7), failed (2b-5 I2/I3, the
 * catalog message plus the request id), or still running in another tab, which the session polls until it ends.
 * A run parked on an approval says nothing here.
 */
export function RunNotice({ notice, onRetry }: Props) {
  const t = useTranslations("chat");
  const locale = useLocale() as Locale;
  // A parked run is not an error: the approval sign is the thread's say, and the composer explains what a new message does.
  if (notice.kind === "awaitingApproval") return null;
  if (notice.kind === "elsewhere") {
    return (
      <OrbNote state="solving" size={20} live className="mb-8">
        <span className="text-foreground font-medium">{t("runningElsewhereTitle")}</span>
        <span className="ml-2">{t("runningElsewhereBody")}</span>
      </OrbNote>
    );
  }
  if (notice.kind === "runCap") return <RunCapNotice requestId={notice.requestId} onRetry={onRetry} />;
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
