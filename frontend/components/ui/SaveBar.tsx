"use client";

import { useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";

type Props = {
  dirty: boolean;
  canSave: boolean;
  /** Why Save is blocked (shown instead of "unsaved"); omit when the only state is "unsaved". */
  errorMessage?: string;
  saving: boolean;
  onSave: () => void;
  onDiscard: () => void;
};

/**
 * Floats over the bottom of the page's content column while something is unsaved, wherever it is mounted: the shell's
 * content column is a containing block for fixed descendants (`contain: layout`), so the bar tracks the sidebar's width
 * and collapsed state without knowing either, and no wrapper's sticky scope can strand it at the end of the form.
 * An in-flow spacer (same height) keeps the last field reachable. When hidden it leaves the accessibility tree
 * entirely (`inert` + `aria-hidden`), and its live region only speaks real changes. The save outcome is a toast
 * (success or the catalog error), so the bar itself only ever says "unsaved" or why Save is blocked.
 * Strings live in the `agents` namespace, where the bar began.
 */
export function SaveBar({ dirty, canSave, errorMessage, saving, onSave, onDiscard }: Props) {
  const t = useTranslations("agents");
  return (
    <>
      <div
        inert={!dirty}
        aria-hidden={!dirty || undefined}
        data-save-bar-visible={dirty || undefined}
        className={cn(
          "ease-out-expo pointer-events-none fixed inset-x-0 bottom-0 z-20 px-4 pb-4 transition-[transform,opacity] duration-300 md:px-6 lg:px-8",
          dirty ? "translate-y-0 opacity-100" : "translate-y-full opacity-0",
        )}
      >
        <div className="bg-card border-outline shadow-lift pointer-events-auto mx-auto flex max-w-5xl flex-wrap items-center gap-3 rounded-lg border px-4 py-3">
          <div aria-live="polite" className="min-w-0">
            {dirty &&
              (errorMessage ? (
                <span className="text-destructive text-sm font-medium">{errorMessage}</span>
              ) : (
                <span className="text-muted-foreground text-sm">{t("unsaved")}</span>
              ))}
          </div>
          <div className="ml-auto flex gap-2">
            <Button variant="ghost" onClick={onDiscard} disabled={saving}>
              {t("discard")}
            </Button>
            <Button onClick={onSave} disabled={!canSave || saving} pending={saving}>
              {saving ? t("saving") : t("save")}
            </Button>
          </div>
        </div>
      </div>
      {/* Room for the floating bar under the last field; collapses when the bar leaves. */}
      <div aria-hidden className={cn("transition-[height] duration-300", dirty ? "h-32 sm:h-24" : "h-0")} />
    </>
  );
}
