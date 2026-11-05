"use client";

import { ChevronsUpDown, Plus, Settings2 } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { cn } from "@/lib/cn";

import type { Organization } from "./contract";
import { knownOrg, rememberOrgs } from "./known-orgs";
import { OrgMenuList } from "./OrgMenuList";
import { OrgDialog } from "./OrgDialog";
import { OrgStatusDot } from "./OrgStatusDot";
import { PAGE_SIZE } from "@/lib/pagination";
import { useLiveOrgId } from "./useLiveOrgId";

const RAIL_TEXT = "md:group-data-[collapsed=true]/shell:sr-only";

type Props = {
  /** The first page of orgs; the menu loads the rest as it scrolls. */
  orgs: Organization[];
  /** Cursor of the page after `orgs`, null when there is none. */
  nextCursor?: string | null;
  current: Organization | null;
  failed?: boolean;
};

/** First code point, not UTF-16 unit: slice(0, 1) would split a surrogate pair into a broken glyph. */
const initialOf = (name: string) => ([...name][0] ?? "").toUpperCase();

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
  useEffect(() => rememberOrgs(serverCurrent ? [...orgs, serverCurrent] : orgs), [orgs, serverCurrent]);
  const current = useLiveCurrentOrg(orgs, serverCurrent);
  const [q, setQ] = useState("");
  const [dialog, setDialog] = useState<"create" | "edit" | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const close = (open: boolean) => !open && setDialog(null);
  const name = plateName(current, failed, t);
  return (
    <>
      <DropdownMenu
        onOpenChange={(open) => {
          if (!open) setQ("");
        }}
      >
        <DropdownMenuTrigger
          ref={triggerRef}
          className={cn(
            "border-sidebar-border hover:bg-sidebar-accent data-[state=open]:bg-sidebar-accent mb-3 flex min-h-12 w-full items-center gap-3 rounded-md border px-3 py-2 text-left transition-colors duration-150",
            "md:group-data-[collapsed=true]/shell:justify-center md:group-data-[collapsed=true]/shell:border-transparent md:group-data-[collapsed=true]/shell:px-0",
          )}
          aria-label={t("switchLabel", { name })}
        >
          <span
            aria-hidden
            className="bg-card border-border grid size-8 shrink-0 place-items-center rounded-full border text-sm font-semibold"
          >
            {initialOf(name)}
          </span>
          <span className={cn("min-w-0 flex-1", RAIL_TEXT)}>
            <span className="block truncate text-sm font-semibold" title={name}>
              {name}
            </span>
            {current && (
              <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
                <OrgStatusDot status={current.ragxStatus} label={t(`status.${current.ragxStatus}`)} />
                {t(`status.${current.ragxStatus}`)}
              </span>
            )}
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
          className="w-(--radix-dropdown-menu-trigger-width) max-w-(--layer-max-width) min-w-56"
        >
          <DropdownMenuLabel>{t("menuLabel")}</DropdownMenuLabel>
          <OrgMenuList
            q={q}
            onQueryChange={setQ}
            initial={{ items: orgs, page: { cursor: nextCursor, limit: PAGE_SIZE.orgSwitcher } }}
            currentId={current?.id}
          />
          <DropdownMenuSeparator />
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
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog === "create" && (
        <OrgDialog mode="create" open onOpenChange={close} returnFocusRef={triggerRef} />
      )}
      {dialog === "edit" && current && (
        <OrgDialog mode="edit" org={current} open onOpenChange={close} returnFocusRef={triggerRef} />
      )}
    </>
  );
}
