"use client";

import { X } from "lucide-react";
import { createContext, useContext } from "react";

import { Button } from "@/components/ui/Button";
import { SheetClose } from "@/components/ui/Sheet";

/** Set by the shell around the nav drawer only; the desktop sidebar renders outside it and gets no close button. */
export const DrawerCloseContext = createContext<string | null>(null);

/** The drawer's close button, a normal flex child of the sidebar header (never positioned against the sheet). */
export function DrawerClose() {
  const label = useContext(DrawerCloseContext);
  if (!label) return null;
  return (
    <SheetClose asChild>
      <Button variant="ghost" size="icon" aria-label={label} title={label} className="ml-auto shrink-0">
        <X aria-hidden />
      </Button>
    </SheetClose>
  );
}
