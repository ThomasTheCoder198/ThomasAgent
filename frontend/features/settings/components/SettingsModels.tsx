"use client";

import { Plus } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { SaveBar } from "@/components/ui/SaveBar";
import { Tabs, TabsContent } from "@/components/ui/Tabs";
import { useBudgetDraft } from "@/features/budget/useBudgetDraft";
import { useOrgBudgetDraft } from "@/features/budget/useOrgBudgetDraft";
import type { Model } from "@/features/registry/types";
import { PageHeader } from "@/features/shell/PageHeader";
import { loadedOr } from "@/lib/api/loaded";

import { combineCaps, saveBarState } from "../save-bar";
import { orgOverrideCount } from "../scope-roles";
import type { SettingsData } from "../server";
import { useSettingsPage, type SettingsTab } from "../useSettingsPage";
import { CapabilityDialog } from "./CapabilityDialog";
import { MembersSlot } from "./MembersSlot";
import { ProviderDialog } from "./ProviderDialog";
import { ProvidersSection } from "./ProvidersSection";
import { RoleList } from "./RoleList";
import { ScopeBudget } from "./ScopeBudget";
import { DiscardDialog, NoOrg } from "./ScopeParts";
import { ScopeHints, ScopeTabs } from "./ScopeTabs";

/** The tab that holds the current org's own settings, which end with the Members section. */
const ORG_TAB: SettingsTab = "org";

/** The Members section closes the org tab; mutations there save at once, so it stays out of the Save bar's draft. */
function OrgMembers({ tab, org }: { tab: SettingsTab; org: { id: string } | null }) {
  if (tab !== ORG_TAB || !org) return null;
  return (
    <div className="mt-10 pb-16">
      <MembersSlot orgId={org.id} selfEmail={null} />
    </div>
  );
}

type Props = SettingsData & {
  /** The org picked in the sidebar switcher; null when core lists none. */
  org: { id: string; name: string } | null;
  /** The org list itself failed to load, which is different from "no org yet". */
  orgsFailed: boolean;
  /** The server-rendered Jobs row, isolated behind its own Suspense boundary. */
  jobsLink: ReactNode;
  /** The scope tab a link opened the page on (`?scope=org`). */
  initialTab?: SettingsTab;
};

/** The role rows above the Budget guard row; its entrance follows theirs. */

type Page = ReturnType<typeof useSettingsPage>;

/** The platform caps and the current org's caps: each its own draft, seen as one by the Save bar and the tab prompt. */
function usePageCaps(
  budget: SettingsData["budget"],
  orgId: string | null,
  orgBudget: SettingsData["orgBudget"],
) {
  const platformCaps = useBudgetDraft(loadedOr(budget, null));
  const orgCaps = useOrgBudgetDraft(orgId, orgBudget && loadedOr(orgBudget, null));
  return { platformCaps, orgCaps, caps: combineCaps([platformCaps, orgCaps]) };
}

/** The caps have their own endpoints but share this page's one Save bar: it saves whichever changed. */
const saveChanged = (page: Page, caps: ReturnType<typeof combineCaps>) =>
  void Promise.all([page.draft.dirty ? page.save() : undefined, caps.dirty ? caps.save() : undefined]);

/**
 * One page, two scope tabs (owner 2026-10-18): the platform default and the org chosen in the sidebar switcher.
 * The draft belongs to the tab being shown; leaving a dirty tab asks first. Providers sit below on every tab.
 */
export function SettingsModels({
  org,
  orgsFailed,
  providers,
  models,
  platformRoles,
  orgRoles,
  budget,
  orgBudget,
  jobsLink,
  initialTab,
}: Props) {
  const t = useTranslations("settings");
  const orgId = org?.id ?? null;
  const orgCapsStatus = orgBudget ?? null;
  const { platformCaps, orgCaps, caps } = usePageCaps(budget, orgId, orgCapsStatus);
  // Unsaved caps (platform or org) count when leaving a tab, and discarding the page discards them too.
  const page = useSettingsPage(orgId, { platformRoles, orgRoles }, caps, initialTab);
  const saveBar = saveBarState(
    { dirty: page.draft.dirty, editable: page.editable, saving: page.saving },
    caps,
  );
  const [addingProvider, setAddingProvider] = useState(false);
  const [editingModel, setEditingModel] = useState<Model | null>(null);
  const overrides = orgOverrideCount(loadedOr(orgRoles ?? { ok: true, data: [] }, []));

  return (
    <div className="h-full overflow-y-auto">
      <Tabs
        value={page.tab}
        onValueChange={(next) => page.changeTab(next as SettingsTab)}
        className="min-h-full gap-0"
      >
        <PageHeader
          title={t("title")}
          body={t("subtitle")}
          actions={
            <Button variant="outline" onClick={() => setAddingProvider(true)}>
              <Plus aria-hidden />
              {t("addProvider")}
            </Button>
          }
        />
        <ScopeTabs orgName={org?.name} overrides={overrides} />
        <TabsContent
          key={`${page.tab}-${page.resetKey}`}
          value={page.tab}
          className="mx-auto w-full max-w-5xl flex-none px-4 pt-6 outline-none md:px-6 lg:px-8"
        >
          <ScopeHints tab={page.tab} />
          {page.editable ? (
            <RoleList
              scope={page.scope}
              providers={loadedOr(providers, [])}
              models={models}
              platformRoles={platformRoles}
              orgRoles={orgRoles}
              draft={page.draft.draft}
              onChange={page.draft.change}
              onEditCapabilities={setEditingModel}
              onSyncProvider={page.syncOne}
            />
          ) : (
            <NoOrg failed={orgsFailed} />
          )}
          <ScopeBudget
            tab={page.tab}
            org={org}
            budget={budget}
            caps={platformCaps}
            orgBudget={orgCapsStatus}
            orgCaps={orgCaps}
          />
          {jobsLink}
          <OrgMembers tab={page.tab} org={org} />
        </TabsContent>
        <ProvidersSection providers={providers} models={models} />
        <SaveBar {...saveBar} onSave={() => saveChanged(page, caps)} onDiscard={page.discard} />
      </Tabs>
      {addingProvider && <ProviderDialog onOpenChange={setAddingProvider} />}
      {editingModel && (
        <CapabilityDialog model={editingModel} onOpenChange={(open) => !open && setEditingModel(null)} />
      )}
      {page.pendingTab && <DiscardDialog onCancel={page.cancelTabChange} onConfirm={page.confirmTabChange} />}
    </div>
  );
}
