"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Locale } from "@/i18n/config";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { formatCost } from "@/lib/format";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import { formatResetsAt } from "./format";
import { RaiseTodayDialog } from "./RaiseTodayDialog";
import type { BudgetRefusal } from "./refusal";

type Props = {
  details: BudgetRefusal;
  /** The org of the chat: an `org`-scope refusal raises this org's own cap, so it needs the id. */
  orgId?: string;
  /** The raise went through: the composer can send again. */
  onRaised: () => void;
  /** The composer's field: after a raise the user's next move is to send, so focus goes back to it. */
  returnFocusRef?: RefObject<HTMLElement | null>;
};

/**
 * D1: shown above the composer when a send was refused for today's cap. It says how much was spent against which
 * cap and when the day turns over, and offers the one way forward, raising today's cap, in a dialog. A refusal by
 * the org's own cap (M6 6.2-5) says so and raises that cap; the platform's refusal raises the platform's.
 */
export function BudgetNotice({ details, orgId, onRaised, returnFocusRef }: Props) {
  const t = useTranslations("budget");
  const locale = useLocale() as Locale;
  const isAdmin = useIsPlatformAdmin();
  const [raising, setRaising] = useState(false);
  // A member (D12) is told to contact an administrator: no figures, and the cap is the admin's to raise.
  if (details.amountsHidden) {
    return (
      <div className="mb-3">
        <InlineAlert title={t("memberDailyExceeded")} />
      </div>
    );
  }
  const isOrg = details.scope === "org";
  // An org refusal can only be raised through its org; without the id there is nothing to offer.
  const canRaise = isAdmin && (!isOrg || orgId !== undefined);
  return (
    <div className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <InlineAlert title={errorDefinitions[ErrorCode.BUDGET_DAILY_EXCEEDED].message[locale]}>
        <p className="text-muted-foreground mt-0.5">
          {t(isOrg ? "orgNoticeBody" : "noticeBody", {
            spent: formatCost(details.spentUsd, locale),
            limit: formatCost(details.limitUsd, locale),
            resetsAt: formatResetsAt(details.resetsAt, locale),
          })}
        </p>
      </InlineAlert>
      {canRaise && (
        <Button className="shrink-0" onClick={() => setRaising(true)}>
          {t("raiseButton")}
        </Button>
      )}
      {raising && (
        <RaiseTodayDialog
          effectiveDailyUsd={details.limitUsd}
          orgId={isOrg ? orgId : undefined}
          onRaised={onRaised}
          onOpenChange={setRaising}
          returnFocusRef={returnFocusRef}
        />
      )}
    </div>
  );
}
