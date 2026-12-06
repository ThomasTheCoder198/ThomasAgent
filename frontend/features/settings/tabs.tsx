import type { ReactNode } from "react";

import { canAccess, type Access } from "@/lib/permissions/access";

import { MembersSlot } from "./components/MembersSlot";
import { SettingsModels } from "./components/SettingsModels";
import type { SettingsData } from "./server";
import type { SettingsTab as ScopeTab } from "./useSettingsPage";

export type SettingsTabId = "models" | "members";

/** What the page has already resolved on the server; a tab's `render` only places it. */
export type SettingsTabContext = {
  access: Access;
  /** The org picked in the sidebar switcher; null when core lists none. */
  org: { id: string; name: string } | null;
  orgsFailed: boolean;
  /** Platform data: loaded for the platform admin only, so a member's page makes no platform request. */
  models: SettingsData | null;
  jobsLink: ReactNode;
  /** The signed-in member's email, so their own row has no actions; null for the platform admin. */
  selfEmail: string | null;
  /** The scope tab a link asked for (`?scope=org`), applied inside the models tab. */
  scope: ScopeTab | undefined;
};

export type SettingsTabDef = {
  id: SettingsTabId;
  /** Key under `settings.` in the messages. */
  label: "tabModels" | "tabMembers";
  /** Keep the tab mounted while another is shown, for a tab that holds unsaved edits. */
  keepAlive?: boolean;
  visible: (ctx: Pick<SettingsTabContext, "access" | "org">) => boolean;
  render: (ctx: SettingsTabContext) => ReactNode;
};

/**
 * The Settings tabs, in order. A new tab (General, Notifications…) is one entry here: the page, the tab bar and the
 * URL handling do not change.
 */
export const SETTINGS_TABS: readonly SettingsTabDef[] = [
  {
    id: "models",
    label: "tabModels",
    keepAlive: true,
    visible: ({ access }) => access.isPlatformAdmin,
    render: ({ models, org, orgsFailed, jobsLink, scope }) =>
      models && (
        <SettingsModels
          org={org}
          orgsFailed={orgsFailed}
          jobsLink={jobsLink}
          initialTab={scope}
          {...models}
        />
      ),
  },
  {
    id: "members",
    label: "tabMembers",
    visible: ({ access, org }) => org !== null && canAccess(access, "members.read"),
    render: ({ org, selfEmail }) => org && <MembersSlot orgId={org.id} selfEmail={selfEmail} />,
  },
];

export const visibleTabs = (ctx: Pick<SettingsTabContext, "access" | "org">) =>
  SETTINGS_TABS.filter((tab) => tab.visible(ctx));

/** `?tab=` when it names a visible tab; otherwise `?scope=org` means the models tab; otherwise the first tab. */
export function initialTabId(
  tabs: readonly SettingsTabDef[],
  params: { tab?: string; scope?: string },
): SettingsTabId | undefined {
  const named = tabs.find((tab) => tab.id === params.tab);
  if (named) return named.id;
  const models = tabs.find((tab) => tab.id === "models");
  if (models && params.scope) return models.id;
  return tabs[0]?.id;
}
