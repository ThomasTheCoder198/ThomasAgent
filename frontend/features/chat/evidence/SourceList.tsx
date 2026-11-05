"use client";

import { ChevronDown } from "lucide-react";
import { useTranslations } from "next-intl";
import { useId, useState } from "react";

import { cn } from "@/lib/cn";

import { CitationRoundel } from "../components/CitationRoundel";
import { groupSources, type Citation, type SourceGroup } from "../run-view";

const SCORE_DIGITS = 2;

type Props = {
  citations: Citation[];
  /** Numbers the answer cited, in order of first appearance. */
  cited: readonly number[];
  selected: number | undefined;
  onSelect: (n: number) => void;
  /** A flat strip of the given rows (no grouping, no "other" fold), for under the page preview. */
  compact?: boolean;
};

type Pick2 = Pick<Props, "selected" | "onSelect">;

const rowClass =
  "hover:bg-accent aria-[current=true]:bg-accent grid min-h-10 w-full items-center gap-3 rounded-md px-2 py-2 text-left text-sm max-md:min-h-11";

/** Section path of a row; two sections of one file must differ where no file heading sits above (FB-6 D5). */
function rowLabel(c: Citation, withFile: boolean): string {
  const path = c.locator && c.locator.section.length > 0 ? c.locator.section.join(" › ") : c.title;
  return withFile ? `${c.fileName} › ${path}` : path;
}

function Row({
  citation: c,
  selected,
  onSelect,
  chip,
  withFile = false,
}: { citation: Citation; chip: boolean; withFile?: boolean } & Pick2) {
  const t = useTranslations("evidence");
  const tChat = useTranslations("chat");
  const section = rowLabel(c, withFile);
  const page = c.locator?.pageStart ? t("pageShort", { page: c.locator.pageStart }) : null;
  return (
    <li>
      <button
        type="button"
        onClick={() => onSelect(c.n)}
        aria-current={c.n === selected ? "true" : undefined}
        className={cn(rowClass, chip ? "grid-cols-[auto_1fr_auto]" : "grid-cols-[1fr_auto]")}
      >
        {chip && <CitationRoundel n={c.n} size="inline" label={tChat("citation", { n: c.n })} />}
        <span className="min-w-0 truncate" title={section}>
          {section}
          {page && <small className="text-muted-foreground ml-2 text-xs">{page}</small>}
        </span>
        {c.locator && (
          <span className="tabular text-muted-foreground text-xs" title={t("score")}>
            {c.locator.score.toFixed(SCORE_DIGITS)}
          </span>
        )}
      </button>
    </li>
  );
}

function Group({
  group,
  chip,
  count,
  ...rest
}: { group: SourceGroup; chip: boolean; count?: boolean } & Pick2) {
  const t = useTranslations("evidence");
  return (
    <li>
      <p className="flex min-w-0 items-center gap-2 px-2 pt-2 text-sm font-semibold">
        <span className="min-w-0 truncate" title={group.fileName}>
          {group.fileName}
        </span>
        {count && (
          <span className="text-muted-foreground shrink-0 text-xs font-normal">
            {t("citedCount", { count: group.items.length })}
          </span>
        )}
      </p>
      <ul className="flex flex-col gap-1">
        {group.items.map((c) => (
          <Row key={c.n} citation={c} chip={chip} {...rest} />
        ))}
      </ul>
    </li>
  );
}

function OtherSources({
  groups,
  total,
  defaultOpen,
  ...rest
}: { groups: SourceGroup[]; total: number; defaultOpen: boolean } & Pick2) {
  const t = useTranslations("evidence");
  const [open, setOpen] = useState(defaultOpen);
  const id = useId();
  if (total === 0) return null;
  return (
    <div className="mt-2">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((v) => !v)}
        className="border-border text-muted-foreground hover:text-foreground text-caption flex min-h-11 w-full items-center justify-between gap-2 rounded-md border border-dashed px-3"
      >
        <span className="truncate">{t("otherSources", { count: total })}</span>
        <ChevronDown
          aria-hidden
          className={cn("size-4 shrink-0 transition-transform", open && "rotate-180")}
        />
      </button>
      {open && (
        <ul id={id} className="mt-1 flex flex-col">
          {groups.map((g) => (
            <Group key={g.key} group={g} chip={false} {...rest} />
          ))}
        </ul>
      )}
    </div>
  );
}

/** The strip under the page preview: the cited rows in citation order (all when none was cited), the rest folded. */
function CompactSources({ citations, cited, selected, onSelect }: Omit<Props, "compact">) {
  const first = cited.flatMap((n) => citations.find((c) => c.n === n) ?? []);
  const rows = first.length > 0 ? first : citations;
  const rest = citations.filter((c) => !rows.includes(c));
  const folded = groupSources(rest, []);
  return (
    <div className="px-3 py-2">
      <ul className="flex flex-col gap-1">
        {rows.map((c) => (
          <Row key={c.n} citation={c} chip withFile selected={selected} onSelect={onSelect} />
        ))}
      </ul>
      <OtherSources
        groups={folded.other}
        total={folded.otherCount}
        defaultOpen={false}
        selected={selected}
        onSelect={onSelect}
      />
    </div>
  );
}

/**
 * Sources of the answer: the ones it cited first, grouped by file under the file name and numbered like its chips;
 * what was retrieved but not cited sits folded under "other sources" (open when nothing was cited, so none vanish).
 */
export function SourceList({ citations, cited, selected, onSelect, compact }: Props) {
  if (compact)
    return <CompactSources citations={citations} cited={cited} selected={selected} onSelect={onSelect} />;
  const grouped = groupSources(citations, cited);
  return (
    <div className="p-3">
      <ul className="flex flex-col">
        {grouped.cited.map((g) => (
          <Group key={g.key} group={g} chip count selected={selected} onSelect={onSelect} />
        ))}
      </ul>
      <OtherSources
        groups={grouped.other}
        total={grouped.otherCount}
        defaultOpen={grouped.cited.length === 0}
        selected={selected}
        onSelect={onSelect}
      />
    </div>
  );
}
