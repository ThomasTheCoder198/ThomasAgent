"use client";

import { FileText } from "lucide-react";
import { useTranslations } from "next-intl";
import { HoverCard } from "radix-ui";
import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/Sheet";
import { cn } from "@/lib/cn";

import type { CitedSource } from "../citation-source";
import { CitationPassage } from "./CitationPassage";

const CARD_OPEN_DELAY_MS = 250;
const CARD_CLOSE_DELAY_MS = 100;
const CARD_OFFSET = 6;
const COARSE_POINTER = "(pointer: coarse)";

type Props = {
  source: CitedSource;
  /** Block k of the first `[n.k]` marker this pill stands for. */
  block?: number;
  /** How many markers of this section the pill collapses; shown as ×N from 2. */
  count?: number;
  /** O4: the citation check doubts the claim this pill backs; flagged, never hidden. */
  flagged?: boolean;
  selected?: boolean;
  onSelect?: (n: number, block?: number) => void;
  /** `compact` is the numbered tag of the Evidence panel (the section is already named beside it); it has no card. */
  variant?: "inline" | "compact";
  className?: string;
};

/** The passage, or where to read it, under the file › section header; shared by the hover card and the touch sheet. */
function CitationDetail({
  source,
  flagged,
  block,
}: {
  source: CitedSource;
  flagged: boolean;
  block?: number;
}) {
  const t = useTranslations("chat");
  return (
    <div className="flex flex-col gap-2 text-sm">
      <p className="text-muted-foreground tabular text-xs tracking-wide break-words uppercase">
        {source.full}
      </p>
      <CitationPassage source={source} block={block} />
      {source.pageStart !== null && (
        <p className="text-muted-foreground tabular text-xs">
          {t("citationPage", { page: source.pageStart })}
        </p>
      )}
      {flagged && <p className="text-warning text-xs font-medium">{t("citationFlagged")}</p>}
    </div>
  );
}

const isTouch = () => !!window.matchMedia?.(COARSE_POINTER).matches;
const opensSheet = (compact: boolean) => !compact && isTouch();

function usePillLabel(source: CitedSource, count: number, flagged: boolean) {
  const t = useTranslations("chat");
  return [
    `${t("citation", { n: source.n })}: ${source.full}`,
    count > 1 ? t("citationRepeats", { count }) : null,
    flagged ? t("citationFlagged") : null,
  ]
    .filter(Boolean)
    .join(". ");
}

const PILL_BASE =
  "text-caption inline-flex h-5.5 items-center gap-1 rounded-full border px-2 align-baseline leading-none font-medium whitespace-nowrap max-md:h-7";
const PILL_FLAGGED = "border-warning bg-warning/10 text-warning border-dashed";
const PILL_PLAIN = "border-foreground/70 text-foreground bg-transparent";
// No box around the glyph's hit area: a halo reaches the 44px touch floor below md.
const PILL_ACTION =
  "focus-visible:ring-ring/60 hover:bg-accent focus-visible:bg-accent relative cursor-pointer focus-visible:ring-2 focus-visible:outline-none max-md:after:absolute max-md:after:-inset-2 max-md:after:content-['']";
const PILL_SELECTED =
  "bg-foreground text-background border-foreground hover:bg-foreground focus-visible:bg-foreground";

const pillLook = (flagged: boolean, className?: string) =>
  cn(PILL_BASE, flagged ? PILL_FLAGGED : PILL_PLAIN, className);

function PillContent({
  source,
  compact,
  count,
  flagged,
}: Pick<Props, "source" | "count" | "flagged"> & { compact: boolean }) {
  return (
    <>
      <FileText aria-hidden className="size-3 shrink-0" />
      <span className={cn("truncate", compact ? "tabular" : "max-w-[16ch]")}>
        {compact ? source.n : source.section}
      </span>
      {count !== undefined && count > 1 && <span aria-hidden>×{count}</span>}
      {flagged && <span aria-hidden>!</span>}
    </>
  );
}

function StaticPill({
  look,
  label,
  title,
  content,
}: {
  look: string;
  label: string;
  title: string;
  content: ReactNode;
}) {
  return (
    <span className={look} aria-label={label} title={title}>
      {content}
    </span>
  );
}

/** The card's content as a bottom sheet, for touch; its button is what selects the source. */
function CitationSheet({
  source,
  flagged,
  block,
  onClose,
  onOpenEvidence,
}: {
  source: CitedSource;
  block?: number;
  flagged: boolean;
  onClose: () => void;
  onOpenEvidence: () => void;
}) {
  const t = useTranslations("chat");
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent side="bottom">
        <SheetHeader>
          <SheetTitle>{source.section}</SheetTitle>
          <SheetDescription className="sr-only">{source.full}</SheetDescription>
        </SheetHeader>
        <div className="flex flex-col gap-4 px-4 pb-6">
          <CitationDetail source={source} flagged={flagged} block={block} />
          <Button onClick={onOpenEvidence}>{t("citationOpenEvidence")}</Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}

function CitationCard({
  source,
  flagged,
  block,
  children,
}: {
  source: CitedSource;
  block?: number;
  flagged: boolean;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    // Touch emulates hover on press; the sheet owns that gesture, so the card stays shut there.
    <HoverCard.Root
      open={open}
      onOpenChange={(next) => setOpen(next && !isTouch())}
      openDelay={CARD_OPEN_DELAY_MS}
      closeDelay={CARD_CLOSE_DELAY_MS}
    >
      <HoverCard.Trigger asChild>{children}</HoverCard.Trigger>
      <HoverCard.Portal>
        <HoverCard.Content
          side="bottom"
          align="start"
          sideOffset={CARD_OFFSET}
          collisionPadding={16}
          className="bg-popover text-popover-foreground border-border shadow-lift z-50 w-80 max-w-(--radix-hover-card-content-available-width) rounded-lg border p-3"
        >
          <CitationDetail source={source} flagged={flagged} block={block} />
        </HoverCard.Content>
      </HoverCard.Portal>
    </HoverCard.Root>
  );
}

/**
 * A citation as a pill: file glyph + the section's name, after the sentence it backs. Flagged is a dashed warning
 * outline with a "!", selected is ink-filled. Hover or focus opens a card with the source; a touch press opens
 * the same content as a bottom sheet (a hover card never opens on touch), and Enter or Space selects it in Evidence.
 */
export function CitationPill({
  source,
  block,
  count = 1,
  flagged = false,
  selected = false,
  onSelect,
  variant = "inline",
  className,
}: Props) {
  const [sheetOpen, setSheetOpen] = useState(false);
  const spoken = usePillLabel(source, count, flagged);
  const compact = variant === "compact";
  const look = pillLook(flagged, className);
  const content = <PillContent source={source} compact={compact} count={count} flagged={flagged} />;
  if (!onSelect) return <StaticPill look={look} label={spoken} title={source.full} content={content} />;
  const select = () => onSelect(source.n, block);
  // Touch has no hover, so the card becomes a sheet whose button does the selecting.
  const press = () => (opensSheet(compact) ? setSheetOpen(true) : select());
  const button = (
    <button
      type="button"
      aria-label={spoken}
      aria-pressed={selected}
      title={compact ? source.full : undefined}
      onClick={press}
      className={cn(look, PILL_ACTION, selected && PILL_SELECTED)}
    >
      {content}
    </button>
  );
  if (compact) return button;
  return (
    <>
      <CitationCard source={source} flagged={flagged} block={block}>
        {button}
      </CitationCard>
      {sheetOpen && (
        <CitationSheet
          source={source}
          block={block}
          flagged={flagged}
          onClose={() => setSheetOpen(false)}
          onOpenEvidence={() => {
            setSheetOpen(false);
            select();
          }}
        />
      )}
    </>
  );
}
