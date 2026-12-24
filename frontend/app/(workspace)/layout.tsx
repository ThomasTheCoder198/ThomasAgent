import { BarChart3, Bot, LibraryBig, Settings, Waypoints } from "lucide-react";
import { cookies, headers } from "next/headers";
import { getTranslations } from "next-intl/server";
import type { ReactNode } from "react";

import { getMe } from "@/features/auth/session";
import { orgHome } from "@/features/orgs/contract";
import { OrgPlate } from "@/features/orgs/OrgPlate";
import { getCurrentOrg } from "@/features/orgs/server";
import { SETTINGS_ROUTE } from "@/features/settings/contract";
import { listRecentsPage } from "@/features/shell/recents-server";
import { CollapseButton } from "@/features/shell/CollapseButton";
import { ShellFrame } from "@/features/shell/ShellFrame";
import { Sidebar, type NavItem } from "@/features/shell/Sidebar";
import { isCollapsedValue, SIDEBAR_COOKIE } from "@/features/shell/sidebar-state";
import { UserMenu } from "@/features/shell/UserMenu";
import { accessFor } from "@/lib/permissions/access";
import { canSeeNav, type NavKey } from "@/lib/permissions/nav";
import { PermissionsProvider } from "@/lib/permissions/PermissionsProvider";
import { pathFromHeaders } from "@/lib/request-path";
import { AGENTS_ROUTE } from "@/features/agents/contract";

export default async function WorkspaceLayout({ children }: { children: ReactNode }) {
  const path = pathFromHeaders(await headers());
  const me = await getMe(path);
  const { user } = me;
  const [t, jar, currentOrg] = await Promise.all([getTranslations(), cookies(), getCurrentOrg()]);
  const { org: current, orgs, orgsNext, failed } = currentOrg;
  const { recents, next: recentsNext } = current
    ? await listRecentsPage(current.id)
    : { recents: [], next: null };
  const access = accessFor(me, current?.id);
  const orgIds = orgs.map((org) => org.id);
  const entries: [NavKey, NavItem][] = [
    ["agents", { href: AGENTS_ROUTE, label: t("shell.agents"), icon: Bot }],
    [
      "knowledgeBases",
      {
        // Straight to the current org's list; /knowledge-bases is the fallback when there is no org yet.
        href: current ? orgHome(current.id) : "/knowledge-bases",
        label: t("shell.knowledgeBases"),
        icon: LibraryBig,
        lines: ["kb"],
        orgScope: { orgIds, serverOrgId: current?.id ?? null },
      },
    ],
    ["tools", { href: "/tools", label: t("shell.tools"), icon: Waypoints, lines: ["app", "mcp", "cmp"] }],
    ["usage", { href: "/usage", label: t("shell.usage"), icon: BarChart3 }],
    ["settings", { href: SETTINGS_ROUTE, label: t("shell.settings"), icon: Settings }],
  ];
  // A nav item the caller cannot read is not rendered at all, so the rail closes up with no gap.
  const items = entries.filter(([key]) => canSeeNav(access, key)).map(([, item]) => item);
  return (
    <PermissionsProvider isPlatformAdmin={access.isPlatformAdmin} permissions={access.permissions}>
      <ShellFrame
        initialCollapsed={isCollapsedValue(jar.get(SIDEBAR_COOKIE)?.value)}
        labels={{
          openMenu: t("shell.openMenu"),
          closeMenu: t("shell.closeMenu"),
          collapse: t("shell.collapse"),
          expand: t("shell.expand"),
          drawerTitle: t("shell.nav"),
        }}
        sidebar={
          <Sidebar
            items={items}
            recents={recents}
            recentsOrgId={current?.id}
            recentsNext={recentsNext}
            recentsOrgIds={orgIds}
            user={user}
            activeHref={path}
            footer={<UserMenu />}
            org={<OrgPlate orgs={orgs} nextCursor={orgsNext} current={current} failed={failed} />}
            toggle={<CollapseButton />}
            labels={{
              newChat: t("shell.newChat"),
              recents: t("shell.recents"),
              recentsEmpty: t("empty.recentsEmpty"),
              recentsRetention: t("shell.recentsRetention"),
              untitled: t("shell.untitled"),
              tenant: t("shell.tenant"),
              nav: t("shell.nav"),
            }}
          />
        }
      >
        {children}
      </ShellFrame>
    </PermissionsProvider>
  );
}
