"use client";

import { useLocale, useTranslations } from "next-intl";

import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import { OrgFilter } from "./OrgFilter";
import {
  lastDayOf,
  presetOf,
  presetRange,
  usageHref,
  USAGE_PRESETS,
  type UsagePreset,
  type UsageRange,
} from "./usage-range";

type Org = { id: string; name: string };

export type FilterProps = {
  /** The range the numbers are for, as the URL carries it. */
  range: UsageRange;
  /** UTC today, so the presets mean the same on the server and in the browser. */
  today: string;
  /** The org picked in the sidebar switcher; null when there is none to filter by. */
  org: Org | null;
  /** The org the numbers are filtered to (any org, not only the current one), or null for every org. */
  selected: Org | null;
  orgId: string | null;
  onNavigate: (href: string) => void;
};

const PRESET_LABEL = { "7d": "preset7", "30d": "preset30", month: "presetMonth" } as const;

/** One row of filters above everything they scope (dataviz): the date range first, then the org. */
export function UsageFilters({ range, today, org, selected, orgId, onNavigate }: FilterProps) {
  const t = useTranslations("usage");
  // A member sees their own org only; the switcher in the sidebar is the way to change it.
  const isAdmin = useIsPlatformAdmin();
  const locale = useLocale();
  const day = (date: string) =>
    new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(
      new Date(`${date}T00:00:00Z`),
    );
  return (
    <div className="flex flex-col gap-3 pb-6">
      <div className="flex flex-wrap items-end gap-x-6 gap-y-4">
        <SegmentedChoice<UsagePreset>
          legend={t("rangeLabel")}
          value={presetOf(range, today)}
          options={USAGE_PRESETS.map((preset) => ({ value: preset, label: t(PRESET_LABEL[preset]) }))}
          onChange={(preset) => onNavigate(usageHref(presetRange(preset, today), orgId))}
          className="w-full sm:w-auto"
        />
        {isAdmin && org && (
          <OrgFilter selected={selected} onChange={(next) => onNavigate(usageHref(range, next))} />
        )}
      </div>
      <p className="text-muted-foreground text-caption">
        {t("rangeShown", { from: day(range.from), to: day(lastDayOf(range)) })}
      </p>
    </div>
  );
}
