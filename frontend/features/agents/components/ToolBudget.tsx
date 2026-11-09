"use client";

import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";

import { budgetLevel } from "../tool-source";

const FULL_PERCENT = 100;

const barClass = { ok: "bg-primary", near: "bg-cmp", over: "bg-destructive" } as const;

/** How many tools this Agent will offer against the per-Agent cap: KB tools plus every source switched on. */
export function ToolBudget({ count, max }: { count: number; max: number }) {
  const t = useTranslations("agents");
  const level = budgetLevel(count, max);
  const label = t("toolsUsage", { count, max });
  return (
    <div className="flex flex-col gap-2">
      <p aria-live="polite" className="text-sm font-semibold">
        {label}
      </p>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={max}
        aria-valuenow={Math.min(count, max)}
        className="bg-muted h-1.5 w-full overflow-hidden rounded-full"
      >
        <div
          className={cn("h-full rounded-full transition-[width] duration-200", barClass[level])}
          style={{ width: `${Math.min(FULL_PERCENT, (count / max) * FULL_PERCENT)}%` }}
        />
      </div>
      <p
        className={cn(
          "text-xs",
          level === "over" ? "text-destructive font-medium" : "text-muted-foreground",
        )}
      >
        {level === "over"
          ? t("toolsOverCap", { max, over: count - max })
          : level === "near"
            ? t("toolsNearCap", { max })
            : t("toolsUsageHint")}
      </p>
    </div>
  );
}
