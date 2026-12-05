"use client";

import { useTranslations } from "next-intl";
import { useContext, useId, useState } from "react";

import { lineIcons } from "@/components/lineIcons";
import { lineBg } from "@/components/lines";
import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";

import { ChatReadOnlyContext } from "../ChatReadOnlyContext";
import type { ToolStation } from "../run-view";
import { SourceBadge } from "./SourceBadge";

export type ApprovalDecision = { approvalId: string; approved: boolean; always?: boolean };

type Props = { station: ToolStation; onDecide: (decision: ApprovalDecision) => void; disabled?: boolean };

function formatArg(value: unknown): string {
  if (Array.isArray(value)) return value.join(", ");
  if (typeof value === "object" && value !== null) return JSON.stringify(value);
  return String(value);
}

/**
 * A card with the tool's own line colour as its left rule: the real arguments the model wants to send, and
 * the owner's three answers. Risky tools never run until one is chosen (spec §7.2, policy `ask`).
 * Once the sign no longer takes an answer (denied, expired, stopped, replaced, interrupted) the card stays as the
 * record of what was asked, stamped with why, and offers no buttons.
 */
export function ApprovalSign({ station, onDecide, disabled }: Props) {
  const t = useTranslations("chat");
  const hintId = useId();
  // One click answers once: the buttons stay locked until the stream replaces this sign with the tool's result.
  const [answered, setAnswered] = useState<string | undefined>(undefined);
  const approvalId = station.approvalId ?? "";
  const locked = disabled || answered === approvalId;
  const decide = (approved: boolean, always = false) => {
    if (locked) return;
    setAnswered(approvalId);
    onDecide({ approvalId, approved, always });
  };
  const readOnly = useContext(ChatReadOnlyContext);
  const closed = station.closedReason;
  return (
    <section
      aria-label={closed ? t(`approvalClosed.${closed}`) : t("approvalTitle")}
      className="border-border bg-card animate-rise relative mt-2 max-w-xl overflow-hidden rounded-sm border py-4 pr-4 pl-5"
    >
      <span aria-hidden className={cn("w-rail absolute inset-y-0 left-0", lineBg[station.line])} />
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <SourceBadge line={station.line} icon={lineIcons[station.line]}>
          {station.source}
        </SourceBadge>
        <b className="font-semibold">{station.title}</b>
        {closed ? (
          <span
            className={cn(
              "ml-auto text-xs font-medium",
              closed === "interrupted" ? "text-destructive" : "text-muted-foreground",
            )}
          >
            {t(`approvalClosed.${closed}`)}
          </span>
        ) : (
          <span className="text-muted-foreground ml-auto text-xs">{t("approvalTitle")}</span>
        )}
      </header>
      <dl className="tabular my-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs leading-relaxed">
        {Object.entries(station.input).map(([key, value]) => (
          <div key={key} className="contents">
            <dt className="text-muted-foreground">{key}</dt>
            <dd className="text-foreground min-w-0 break-words">{formatArg(value)}</dd>
          </div>
        ))}
      </dl>
      {!closed && !readOnly && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Button disabled={locked} onClick={() => decide(true)}>
              {t("approve")}
            </Button>
            <Button variant="outline" disabled={locked} onClick={() => decide(false)}>
              {t("deny")}
            </Button>
            <Button
              variant="ghost"
              disabled={locked}
              onClick={() => decide(true, true)}
              aria-describedby={hintId}
              className="font-medium"
            >
              {t("alwaysAllow")}
            </Button>
          </div>
          {/* OD-3: always allow sets the tool's policy for the whole org, so the sign says so before the click. */}
          <p id={hintId} className="text-muted-foreground mt-2 text-xs">
            {t("alwaysAllowHint")}
          </p>
        </>
      )}
    </section>
  );
}
