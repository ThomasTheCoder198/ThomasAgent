"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from "@/components/ui/AlertDialog";

function regularClick(event: MouseEvent) {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !event.ctrlKey &&
    !event.metaKey &&
    !event.shiftKey &&
    !event.altKey
  );
}

function navigableAnchor(event: MouseEvent): HTMLAnchorElement | null {
  if (!regularClick(event)) return null;
  const anchor = event.target instanceof Element ? event.target.closest("a[href]") : null;
  if (!(anchor instanceof HTMLAnchorElement)) return null;
  return anchor.target === "_blank" ||
    anchor.hasAttribute("download") ||
    anchor.origin !== location.origin ||
    anchor.href === location.href
    ? null
    : anchor;
}

/** Keep source edits safe when a tab or workspace link would unmount their independent draft. */
export function useToolSourceNavigation() {
  const t = useTranslations("agents");
  const router = useRouter();
  const status = useRef({ dirty: false, saving: false });
  const [pending, setPending] = useState<(() => void) | null>(null);
  const onStateChange = useCallback((dirty: boolean, saving: boolean) => {
    status.current = { dirty, saving };
  }, []);
  const navigate = useCallback((action: () => void) => {
    if (status.current.saving) return;
    if (status.current.dirty) setPending(() => action);
    else action();
  }, []);
  useEffect(() => {
    function unload(event: BeforeUnloadEvent) {
      if (!status.current.dirty && !status.current.saving) return;
      event.preventDefault();
      event.returnValue = "";
    }
    function link(event: MouseEvent) {
      if (!status.current.dirty && !status.current.saving) return;
      const anchor = navigableAnchor(event);
      if (!anchor) return;
      event.preventDefault();
      event.stopPropagation();
      navigate(() => router.push(anchor.href));
    }
    window.addEventListener("beforeunload", unload);
    document.addEventListener("click", link, true);
    return () => {
      window.removeEventListener("beforeunload", unload);
      document.removeEventListener("click", link, true);
    };
  }, [navigate, router]);
  const dialog = (
    <AlertDialog
      open={pending !== null}
      onOpenChange={(open) => {
        if (!open) setPending(null);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("toolsLeaveTitle")}</AlertDialogTitle>
          <AlertDialogDescription>{t("toolsLeaveHint")}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t("toolsStay")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => {
              status.current.dirty = false;
              pending?.();
              setPending(null);
            }}
          >
            {t("toolsLeave")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
  return { onStateChange, navigate, dialog };
}
