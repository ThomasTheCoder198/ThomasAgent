"use client";

import { useRef, useState, type ComponentProps } from "react";

import { Button } from "@/components/ui/Button";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import { OrgDialog } from "./OrgDialog";

type Props = Pick<ComponentProps<typeof Button>, "variant" | "size" | "className"> & { label: string };

/**
 * For a page with nothing to show without an org: opens the switcher's create dialog in place. Only the platform admin
 * creates orgs, so a member is offered nothing.
 */
export function CreateOrgButton({ label, ...button }: Props) {
  const isAdmin = useIsPlatformAdmin();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  if (!isAdmin) return null;
  return (
    <>
      <Button ref={trigger} {...button} onClick={() => setOpen(true)}>
        {label}
      </Button>
      {open && <OrgDialog mode="create" open onOpenChange={setOpen} returnFocusRef={trigger} />}
    </>
  );
}
