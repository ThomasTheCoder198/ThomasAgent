"use client";

import { ChevronsUpDown, Plus, Settings2 } from "lucide-react";
import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { cn } from "@/lib/cn";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import type { Organization } from "./contract";
import { knownOrg, rememberOrgs } from "./known-orgs";
import { OrgMenuList } from "./OrgMenuList";
import { OrgAvatar } from "./OrgAvatar";
import { DeletedOrgsDialog } from "./DeletedOrgsDialog";
import { OrgDialog } from "./OrgDialog";
import { OrgStatusLine } from "./OrgStatusDot";
import { PAGE_SIZE } from "@/lib/pagination";
import { useLiveOrgId } from "./useLiveOrgId";

const RAIL_TEXT = "md:group-data-[collapsed=true]/shell:sr-only";
const DELETION_POLL_MS = 3000;

type Props = {
  /** The first page of orgs; the menu loads the rest as it scrolls. */
  orgs: Organization[];
  /** Cursor of the page after `orgs`, null when there is none. */
  nextCursor?: string | null;
  current: Organization | null;
  failed?: boolean;
};

const plateName = (
  current: Organization | null,
  failed: boolean | undefined,
  t: (key: "unavailable" | "none") => string,
) => current?.name ?? (failed ? t("unavailable") : t("none"));

function useLiveCurrentOrg(orgs: Organization[], serverCurrent: Organization | null): Organization | null {
  const liveId = useLiveOrgId(
    orgs.map((org) => org.id),
    serverCurrent?.id ?? null,
  );
  return orgs.find((org) => org.id === liveId) ?? (liveId ? knownOrg(liveId) : undefined) ?? serverCurrent;
}

/** The org the operator is working in, on the sign under the brand; switching is a link, not a client state. */
export function OrgPlate({ orgs, nextCursor = null, current: serverCurrent, failed }: Props) {
  const t = useTranslations("orgs");
  // Creating, editing and deleting orgs are platform-admin routes: a member only switches between their own.
  const isAdmin = useIsPlatformAdmin();
  const router = useRouter();
  const deleting = orgs.some((org) => org.ragxStatus === "deleting");
  useEffect(() => {
    if (!deleting) return;
    const timer = setInterval(() => router.refresh(), DELETION_POLL_MS);
    return () => clearInterval(timer);
  }, [deleting, router]);
  useEffect(() => rememberOrgs(serverCurrent ? [...orgs, serverCurrent] : orgs), [orgs, serverCurrent]);
  const current = useLiveCurrentOrg(orgs, serverCurrent);
  const [q, setQ] = useState("");
  const [menuOpen, setMenuOpen] = useState(false);
  const [dialog, setDialog] = useState<"create" | "edit" | "deleted" | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const close = (open: boolean) => !open && setDialog(null);
  const name = plateName(current, failed, t);
  return (
    <>
      <DropdownMenu
        open={menuOpen}
        onOpenChange={(open) => {
          setMenuOpen(open);
          if (!open) setQ("");
        }}
      >
        <DropdownMenuTrigger
          ref={triggerRef}
          className={cn(
            "bg-sidebar-accent/60 hover:bg-sidebar-accent data-[state=open]:bg-sidebar-accent mb-3 flex min-h-12 w-full items-center gap-3 rounded-md px-3 py-2 text-left transition-colors duration-150",
            "md:group-data-[collapsed=true]/shell:justify-center md:group-data-[collapsed=true]/shell:bg-transparent md:group-data-[collapsed=true]/shell:px-0",
          )}
          aria-label={t("switchLabel", { name })}
        >
          <OrgAvatar name={name} className="bg-card" />
          <span className={cn("min-w-0 flex-1", RAIL_TEXT)}>
            <span className="block truncate text-sm font-semibold" title={name}>
              {name}
            </span>
            {current && <OrgStatusLine status={current.ragxStatus} />}
          </span>
          <ChevronsUpDown aria-hidden className={cn("text-muted-foreground size-4 shrink-0", RAIL_TEXT)} />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          onEscapeKeyDown={(event) => {
            if (!q) return;
            event.preventDefault();
            setQ("");
          }}
          align="start"
          className="border-divider w-(--radix-dropdown-menu-trigger-width) max-w-(--layer-max-width) min-w-64 p-0"
        >
          <DropdownMenuLabel className="px-4 pt-3 pb-1">{t("menuLabel")}</DropdownMenuLabel>
          <div className="px-1 pb-1">
            <OrgMenuList
              key={orgs.map((org) => `${org.id}:${org.updatedAt}`).join(",")}
              q={q}
              onQueryChange={setQ}
              initial={{ items: orgs, page: { cursor: nextCursor, limit: PAGE_SIZE.orgSwitcher } }}
              currentId={current?.id}
              onDone={() => {
                setMenuOpen(false);
                setQ("");
              }}
            />
          </div>
          {isAdmin && (
            <DropdownMenuGroup className="bg-sidebar-accent/60 p-1">
              {current && (
                <DropdownMenuItem onSelect={() => setDialog("edit")}>
                  <Settings2 aria-hidden className="size-4" />
                  {t("settings")}
                </DropdownMenuItem>
              )}
              <DropdownMenuItem onSelect={() => setDialog("create")}>
                <Plus aria-hidden className="size-4" />
                {t("new")}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setDialog("deleted")}>{t("deletedTitle")}</DropdownMenuItem>
            </DropdownMenuGroup>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog === "deleted" && <DeletedOrgsDialog open onOpenChange={close} returnFocusRef={triggerRef} />}
      {dialog === "create" && (
        <OrgDialog mode="create" open onOpenChange={close} returnFocusRef={triggerRef} />
      )}
      {dialog === "edit" && current && (
        <OrgDialog mode="edit" org={current} open onOpenChange={close} returnFocusRef={triggerRef} />
      )}
    </>
  );
}
