import type { LucideIcon } from "lucide-react";
import { SquarePen } from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";

import { BrandMark } from "@/components/BrandMark";
import { LineDots } from "@/components/LineDots";
import type { Line } from "@/components/lines";
import { Button } from "@/components/ui/Button";
import type { SessionUser } from "@/features/auth/types";
import { NEW_CHAT_ROUTE } from "@/features/orgs/contract";
import { APP_NAME } from "@/features/pwa/brand";
import { cn } from "@/lib/cn";
import { initialOf } from "@/lib/format";

import { DrawerClose } from "./DrawerClose";
import { NavGroup } from "./NavGroup";
import { NavLink, type OrgScope } from "./NavLink";
import { RecentsList } from "./RecentsList";
import type { RecentItem } from "./recents";
import { rowLink } from "./sidebar-style";

export type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  lines?: Line[];
  /** Makes `href` follow the org in the URL, with the server-resolved org as fallback. */
  orgScope?: OrgScope;
};
export type { RecentItem } from "./recents";
type SidebarLabels = {
  newChat: string;
  recents: string;
  recentsEmpty: string;
  /** Conversations are deleted after 30 days without activity (core job, Task 2a-7). */
  recentsRetention: string;
  /** Name of a conversation whose title is still empty (titles arrive with Task 2b-7). */
  untitled: string;
  tenant: string;
  nav: string;
};

type Props = {
  items: NavItem[];
  recents: RecentItem[];
  /** Org of `recents` and the cursor of its next page; the list scrolls on from there. */
  recentsOrgId?: string;
  recentsNext?: string | null;
  /** The orgs the server listed, so the recents can follow an org switch the layout did not re-render for. */
  recentsOrgIds?: readonly string[];
  user: SessionUser;
  labels: SidebarLabels;
  activeHref: string;
  footer?: ReactNode;
  /** The org switcher, under the brand. */
  org?: ReactNode;
  /** Desktop collapse control, rendered beside the brand. */
  toggle?: ReactNode;
  className?: string;
};

/** Folded to the icon rail (desktop only): text stays for screen readers, decoration goes. */
const RAIL_TEXT = "md:group-data-[collapsed=true]/shell:sr-only";
const RAIL_GONE = "md:group-data-[collapsed=true]/shell:hidden";
const RAIL_CENTER =
  "md:group-data-[collapsed=true]/shell:justify-center md:group-data-[collapsed=true]/shell:px-0";

function PrimaryActions({ labels }: Pick<Props, "labels">) {
  return (
    <Button asChild className={cn("w-full", "md:group-data-[collapsed=true]/shell:px-0")}>
      <Link href={NEW_CHAT_ROUTE} title={labels.newChat}>
        <SquarePen aria-hidden />
        <span className={RAIL_TEXT}>{labels.newChat}</span>
      </Link>
    </Button>
  );
}

function OwnerPlate({ user, labels, footer }: Pick<Props, "user" | "labels" | "footer">) {
  const name = user.displayName || user.email;
  return (
    <div
      className={cn(
        "border-divider mt-auto flex items-center gap-3 border-t pt-3",
        "md:group-data-[collapsed=true]/shell:flex-col md:group-data-[collapsed=true]/shell:gap-2",
      )}
    >
      <span
        title={name}
        className="bg-sidebar-accent grid size-8 shrink-0 place-items-center rounded-full text-sm font-semibold"
        aria-hidden
      >
        {initialOf(name)}
      </span>
      <span className={cn("min-w-0 flex-1 text-sm leading-tight", RAIL_TEXT)}>
        <span className="block truncate font-medium">{name}</span>
        <small className="text-muted-foreground block truncate text-xs">{labels.tenant}</small>
      </span>
      {footer}
    </div>
  );
}

/** Brand, org switcher, new chat, navigation, recents and the owner plate on the sidebar surface. */
export function Sidebar({
  items,
  recents,
  recentsOrgId,
  recentsNext,
  recentsOrgIds,
  user,
  labels,
  activeHref,
  footer,
  org,
  toggle,
  className,
}: Props) {
  return (
    <aside
      className={cn(
        "bg-sidebar text-sidebar-foreground border-sidebar-border ease-out-expo flex h-full w-64 shrink-0 flex-col border-r px-3 pb-3 transition-[width] duration-300 max-md:w-full",
        "md:group-data-[collapsed=true]/shell:w-16",
        className,
      )}
    >
      <div
        className={cn(
          "flex h-14 shrink-0 items-center justify-between gap-2 px-3",
          "md:group-data-[collapsed=true]/shell:h-auto md:group-data-[collapsed=true]/shell:flex-col md:group-data-[collapsed=true]/shell:px-0 md:group-data-[collapsed=true]/shell:py-3",
        )}
      >
        <BrandMark label={APP_NAME} labelClassName={RAIL_TEXT} />
        {toggle}
        <DrawerClose />
      </div>
      {org}
      <PrimaryActions labels={labels} />
      <nav aria-label={labels.nav} className="mt-6 flex flex-col gap-1">
        <NavGroup>
          {items.map(({ href, label, icon: Icon, lines, orgScope }) => (
            <NavLink
              key={href}
              href={href}
              orgScope={orgScope}
              match="section"
              serverPath={activeHref}
              title={label}
              indicator
              className={cn(rowLink, "gap-3 px-3 font-medium", RAIL_CENTER)}
            >
              <Icon
                aria-hidden
                className="group-aria-[current=page]/row:text-primary size-4 shrink-0 transition-colors"
              />
              <span className={RAIL_TEXT}>{label}</span>
              {lines && (
                <span className={cn("ml-auto", RAIL_GONE)}>
                  <LineDots lines={lines} size="md" />
                </span>
              )}
            </NavLink>
          ))}
        </NavGroup>
      </nav>
      <div className={cn("flex min-h-0 flex-1 flex-col", RAIL_GONE)}>
        <RecentsList
          recents={recents}
          orgId={recentsOrgId}
          next={recentsNext}
          orgIds={recentsOrgIds}
          viewerId={user.id}
          labels={labels}
          activeHref={activeHref}
        />
      </div>
      <OwnerPlate user={user} labels={labels} footer={footer} />
    </aside>
  );
}
