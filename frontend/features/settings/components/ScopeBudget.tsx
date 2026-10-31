"use client";

import { BudgetSection } from "@/features/budget/BudgetSection";
import { OrgBudgetSection } from "@/features/budget/OrgBudgetSection";
import type { BudgetDraft } from "@/features/budget/useBudgetDraft";
import type { OrgBudgetDraft } from "@/features/budget/useOrgBudgetDraft";
import type { Loaded } from "@/lib/api/loaded";
import type { BudgetStatus, OrgBudgetStatus } from "@/lib/core/types";

import { SETTINGS_ROLE_ROW_COUNT } from "../row-index";
import type { SettingsTab } from "../useSettingsPage";

type Props = {
  tab: SettingsTab;
  org: { id: string } | null;
  budget: Loaded<BudgetStatus>;
  caps: BudgetDraft;
  orgBudget: Loaded<OrgBudgetStatus> | null;
  orgCaps: OrgBudgetDraft;
};

/** The Budget row of the tab shown: the platform's caps on the platform tab, the org's own caps on the org tab. */
export function ScopeBudget({ tab, org, budget, caps, orgBudget, orgCaps }: Props) {
  if (tab === "platform")
    return <BudgetSection status={budget} draft={caps} index={SETTINGS_ROLE_ROW_COUNT} />;
  if (!org || !orgBudget) return null;
  // The page owns the draft (one Save bar); it starts over with the new org's caps when the sidebar switches org.
  return (
    <OrgBudgetSection orgId={org.id} status={orgBudget} draft={orgCaps} index={SETTINGS_ROLE_ROW_COUNT} />
  );
}
