"use client";

import { ChevronRight } from "lucide-react";
import { useTranslations } from "next-intl";
import Link from "next/link";

import { Button } from "@/components/ui/Button";
import { Label } from "@/components/ui/Label";
import { Switch } from "@/components/ui/Switch";
import { cn } from "@/lib/cn";

import { sourceProblem, type AgentSource } from "../tool-source";
import { AGENT_SOURCE_ROW_MIN_HEIGHT_PX } from "../contract";

/** The dot beside a status word; the word always carries the meaning, the colour only helps scanning. */
const problemDot: Record<NonNullable<ReturnType<typeof sourceProblem>>, string> = {
  unreachable: "bg-error-solid",
  error: "bg-error-solid",
  rejected: "bg-error-solid",
  unavailable: "bg-error-solid",
  auth_required: "bg-warning",
  unknown: "bg-muted-foreground",
};

function SourceFacts({ source, id, changed }: { source: AgentSource; id: string; changed: boolean }) {
  const t = useTranslations("agents");
  const tm = useTranslations("mcp");
  const tc = useTranslations("composio");
  const problem = sourceProblem(source);
  const review = source.reviewCount ?? 0;
  return (
    <p
      id={id}
      className="text-muted-foreground flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-xs"
    >
      {source.slug && (
        <span className="tabular max-w-full truncate" title={source.slug}>
          {source.slug}
        </span>
      )}
      <span className="tabular-nums">
        {source.inactive ? t("sourceInactive") : t("sourceToolCount", { count: source.toolCount })}
      </span>
      {review > 0 && (
        <span className="text-foreground font-medium">{t("sourceReview", { count: review })}</span>
      )}
      {problem && (
        <span className="text-foreground inline-flex items-center gap-1.5">
          <span aria-hidden className={cn("size-2 shrink-0 rounded-full", problemDot[problem])} />
          {source.line === "cmp" ? tc("status." + problem) : tm("status." + problem)}
        </span>
      )}
      {changed && <span className="text-foreground font-medium">{t("sourceUnsaved")}</span>}
    </p>
  );
}

/**
 * One source in an Agent's picker: the switch is the row's one control, so the name is its label; the facts line
 * says what switching it on gives (eligible tools) and anything that holds it back. Manage opens the source's own page.
 */
export function AgentSourceRow({
  source,
  checked,
  changed,
  disabled,
  onToggle,
}: {
  source: AgentSource;
  checked: boolean;
  /** Differs from what is saved; the Save bar owns the save, the row only marks it. */
  changed: boolean;
  disabled: boolean;
  onToggle: () => void;
}) {
  const t = useTranslations("agents");
  const control = `source-${source.sourceId}`;
  const facts = `source-facts-${source.sourceId}`;
  return (
    <li
      className="flex min-w-0 items-center gap-2 py-2"
      style={{ minHeight: AGENT_SOURCE_ROW_MIN_HEIGHT_PX }}
    >
      <div className="min-w-0 flex-1">
        <Label htmlFor={control} className="block truncate text-sm font-medium" title={source.name}>
          {source.name}
        </Label>
        <SourceFacts source={source} id={facts} changed={changed} />
      </div>
      <Button
        asChild
        variant="ghost"
        size="icon"
        className="text-muted-foreground hover:text-foreground shrink-0"
      >
        <Link href={source.href} aria-label={`${t("manage")}: ${source.name}`} title={t("manage")}>
          <ChevronRight aria-hidden />
        </Link>
      </Button>
      <Label htmlFor={control} className="flex size-11 shrink-0 items-center justify-center">
        <Switch
          id={control}
          aria-label={source.name}
          aria-describedby={facts}
          checked={checked}
          disabled={disabled}
          onCheckedChange={onToggle}
        />
      </Label>
    </li>
  );
}
