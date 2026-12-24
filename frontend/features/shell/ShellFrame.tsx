"use client";

import { usePathname } from "next/navigation";
import { useMemo, useState, type MouseEvent, type ReactNode } from "react";

import { BrandMark } from "@/components/BrandMark";
import { Sheet, SheetContent, SHEET_CHROME_NONE, SheetTitle } from "@/components/ui/Sheet";
import { APP_NAME } from "@/features/pwa/brand";
import { useIsBelowMd } from "@/hooks/useMediaQuery";

import { DrawerCloseContext } from "./DrawerClose";
import { MenuButton } from "./MenuButton";
import { RemovedRecentsProvider } from "./removed-recents";
import { pageOwnsHeader, ShellMenuContext, type ShellMenu } from "./shell-menu";
import { useSidebarRail } from "./useSidebarRail";

type Props = {
  sidebar: ReactNode;
  initialCollapsed: boolean;
  labels: { openMenu: string; closeMenu: string; collapse: string; expand: string; drawerTitle: string };
  children: ReactNode;
};

/**
 * Desktop: the sidebar sits on the left, full or folded to an icon rail (it reads `data-collapsed` through the
 * `group/shell` variant). Below `md` the same sidebar opens in a left Sheet; pages with their own header carry
 * the menu button, other pages get a 56px top bar with the menu button and the brand.
 */
export function ShellFrame({ sidebar, initialCollapsed, labels, children }: Props) {
  const pathname = usePathname() ?? "";
  const belowMd = useIsBelowMd();
  const rail = useSidebarRail(initialCollapsed);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [shownPath, setShownPath] = useState(pathname);
  // Navigating from inside the drawer should land on the page, not leave the drawer covering it; growing past
  // md has no drawer to keep open.
  if (pathname !== shownPath || (drawerOpen && !belowMd)) {
    setShownPath(pathname);
    setDrawerOpen(false);
  }

  const menu = useMemo<ShellMenu>(
    () => ({
      open: () => setDrawerOpen(true),
      label: labels.openMenu,
      expanded: drawerOpen,
      collapsed: rail.collapsed,
      toggleCollapsed: rail.toggleCollapsed,
      collapseLabel: labels.collapse,
      expandLabel: labels.expand,
    }),
    [labels.openMenu, labels.collapse, labels.expand, drawerOpen, rail.collapsed, rail.toggleCollapsed],
  );

  // A link inside the drawer (the menus portal out of it, but React events still bubble) ends the visit.
  function closeOnLink(event: MouseEvent) {
    if ((event.target as HTMLElement).closest("a")) setDrawerOpen(false);
  }

  return (
    <RemovedRecentsProvider>
      <ShellMenuContext.Provider value={menu}>
        <div className="group/shell flex h-dvh overflow-hidden" data-collapsed={rail.collapsed}>
          <div className="hidden md:flex">{sidebar}</div>
          <Sheet open={drawerOpen} onOpenChange={setDrawerOpen}>
            <SheetContent
              side="left"
              chrome={SHEET_CHROME_NONE}
              showCloseButton={false}
              aria-describedby={undefined}
              onClick={closeOnLink}
              className="bg-sidebar text-sidebar-foreground gap-0 border-r md:hidden"
            >
              <SheetTitle className="sr-only">{labels.drawerTitle}</SheetTitle>
              <DrawerCloseContext.Provider value={labels.closeMenu}>{sidebar}</DrawerCloseContext.Provider>
            </SheetContent>
          </Sheet>
          {/* `contain: layout` makes this column the containing block of fixed descendants, so the floating SaveBar spans the
              content beside the sidebar (full or rail) instead of the window. */}
          <div className="flex min-w-0 flex-1 flex-col [contain:layout]">
            {!pageOwnsHeader(pathname) && (
              <header className="bg-sidebar border-divider flex h-14 shrink-0 items-center gap-2 border-b px-2 md:hidden">
                <MenuButton />
                <BrandMark label={APP_NAME} />
              </header>
            )}
            <main className="min-h-0 min-w-0 flex-1">{children}</main>
          </div>
        </div>
      </ShellMenuContext.Provider>
    </RemovedRecentsProvider>
  );
}
