"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { useTranslations } from "next-intl";
import type { KeyboardEvent } from "react";

import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";

type Props = {
  page: number;
  canPrev: boolean;
  canNext: boolean;
  onPrev: () => void;
  onNext: () => void;
  loading?: boolean;
  /** Overrides "Page n", e.g. "Page 2 of 4" when the source knows the total. */
  label?: string;
  className?: string;
};

const INPUT_TAGS = new Set(["INPUT", "TEXTAREA", "SELECT"]);

/**
 * Prev / Next over a cursor stack. Hidden when there is a single page. `←` / `→` flip the page when the focus is
 * inside the list region that carries `onKeyDown={pagerKeyDown(...)}` (see `pagerKeyHandler`).
 */
export function Pager({ page, canPrev, canNext, onPrev, onNext, loading, label, className }: Props) {
  const t = useTranslations("pager");
  if (!canPrev && !canNext) return null;
  return (
    <nav aria-label={t("label")} className={cn("flex items-center justify-end gap-2 pt-3", className)}>
      <span aria-live="polite" className="text-muted-foreground mr-1 text-sm tabular-nums">
        {label ?? t("page", { page })}
      </span>
      <Button
        variant="outline"
        size="icon"
        aria-label={t("prev")}
        title={t("prev")}
        disabled={!canPrev || loading}
        onClick={onPrev}
      >
        <ChevronLeft aria-hidden />
      </Button>
      <Button
        variant="outline"
        size="icon"
        aria-label={t("next")}
        title={t("next")}
        disabled={!canNext || loading}
        onClick={onNext}
      >
        <ChevronRight aria-hidden />
      </Button>
    </nav>
  );
}

/** An `onKeyDown` for the list region: ArrowLeft / ArrowRight page, except while typing in a field. */
export function pagerKeyHandler(pager: Pick<Props, "canPrev" | "canNext" | "onPrev" | "onNext" | "loading">) {
  return (event: KeyboardEvent) => {
    if (INPUT_TAGS.has((event.target as HTMLElement).tagName) || pager.loading) return;
    if (event.key === "ArrowLeft" && pager.canPrev) pager.onPrev();
    if (event.key === "ArrowRight" && pager.canNext) pager.onNext();
  };
}
