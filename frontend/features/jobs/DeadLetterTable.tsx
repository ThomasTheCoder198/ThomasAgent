"use client";

import { RotateCcw, Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId } from "react";

import { Button } from "@/components/ui/Button";
import { useCan } from "@/lib/permissions/useCan";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { errorMessageOf } from "@/features/inspector/step-view";
import type { Locale } from "@/i18n/config";
import type { DeadLetter, DeadLetterSource, DeadLetterSourceList } from "@/lib/core/types";
import { formatDateTime } from "@/lib/format";

import { ID_FIELDS, SOURCE_LABELS } from "./contract";

export type PendingJob = { kind: "entry"; entryId: string } | { kind: "all"; source: DeadLetterSource };

type Props = {
  list: DeadLetterSourceList;
  pending: PendingJob | undefined;
  onReplay: (entry: DeadLetter) => void;
  onReplayAll: (source: DeadLetterSource) => void;
  onDiscard: (entry: DeadLetter) => void;
};

/** What the failed job named (file, KB, run, conversation) in mono, in the order they read best. */
function IdsLine({ entry }: { entry: DeadLetter }) {
  const t = useTranslations("jobs.idLabel");
  const present = ID_FIELDS.flatMap((field) => {
    const value = entry.ids[field];
    return value ? [{ field, value }] : [];
  });
  if (present.length === 0) return null;
  return (
    <p className="tabular text-muted-foreground text-xs break-all">
      {present.map(({ field, value }, index) => (
        <span key={field}>
          {index > 0 && " · "}
          {t(field)} {value}
        </span>
      ))}
    </p>
  );
}

function EntryRow({
  entry,
  busy,
  onReplay,
  onDiscard,
}: {
  entry: DeadLetter;
  busy: boolean;
  onReplay: Props["onReplay"];
  onDiscard: Props["onDiscard"];
}) {
  const t = useTranslations("jobs");
  const locale = useLocale() as Locale;
  const rowId = useId();
  // Replay is `debug.update`, discard is `debug.delete`; a reader sees the failed jobs only.
  const canReplay = useCan("debug.update");
  const canDiscard = useCan("debug.delete");
  return (
    <li className="border-divider flex flex-col gap-3 border-t py-3 first:border-t-0 md:flex-row md:items-center md:gap-6">
      <div id={rowId} className="flex min-w-0 flex-1 flex-col gap-1">
        <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
          <span className="tabular font-medium">{entry.errorCode}</span>
          <span className="text-muted-foreground">{errorMessageOf(entry.errorCode, locale)}</span>
        </p>
        <IdsLine entry={entry} />
        <p className="tabular text-muted-foreground text-xs">
          {t("failedAt", { time: formatDateTime(entry.failedAt, locale) })}
          {" · "}
          {t("deliveries", { count: entry.deliveries })}
        </p>
        <p className="tabular text-muted-foreground text-xs break-all">
          {t("requestId", { id: entry.requestId })}
        </p>
      </div>
      <div className="flex shrink-0 gap-2">
        {canReplay && entry.replayable && (
          <Button
            variant="outline"
            size="sm"
            aria-describedby={rowId}
            disabled={busy}
            onClick={() => onReplay(entry)}
          >
            <RotateCcw aria-hidden />
            {t("replay")}
          </Button>
        )}
        {canDiscard && (
          <Button
            variant="ghost"
            size="sm"
            aria-describedby={rowId}
            disabled={busy}
            onClick={() => onDiscard(entry)}
          >
            <Trash2 aria-hidden />
            {t("discard")}
          </Button>
        )}
      </div>
    </li>
  );
}

function SourceBody({
  list,
  busyEntry,
  onReplay,
  onDiscard,
}: Pick<Props, "list" | "onReplay" | "onDiscard"> & { busyEntry: string | undefined }) {
  const t = useTranslations("jobs");
  if (list.status === "unavailable")
    return (
      <InlineAlert title={t("unavailable")} detail={t("unavailableHint")}>
        {list.requestId && (
          <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
            {t("requestId", { id: list.requestId })}
          </p>
        )}
      </InlineAlert>
    );
  if (list.entries.length === 0) return <p className="text-muted-foreground text-sm">{t("empty")}</p>;
  return (
    <ul>
      {list.entries.map((entry) => (
        <EntryRow
          key={entry.entryId}
          entry={entry}
          busy={busyEntry === entry.entryId}
          onReplay={onReplay}
          onDiscard={onDiscard}
        />
      ))}
    </ul>
  );
}

type HeaderProps = Pick<Props, "list" | "pending" | "onReplayAll"> & { headingId: string };

/** The queue's name, how many entries it lists and, for ragx queues with entries, the replay-all action. */
function SourceHeader({ list, pending, onReplayAll, headingId }: HeaderProps) {
  const t = useTranslations("jobs");
  const entries = list.status === "ok" ? list.entries : [];
  const canReplay = useCan("debug.update");
  const replayable = canReplay && entries.length > 0 && entries.every((entry) => entry.replayable);
  return (
    <header className="mb-3 flex flex-wrap items-center gap-x-3 gap-y-2">
      <h2 id={headingId} className="text-lg font-semibold tracking-tight">
        {t(`sources.${SOURCE_LABELS[list.source]}`)}
      </h2>
      {entries.length > 0 && (
        <span className="tabular text-muted-foreground text-sm">{t("count", { count: entries.length })}</span>
      )}
      {replayable && (
        <Button
          variant="outline"
          size="sm"
          className="sm:ml-auto"
          pending={pending?.kind === "all" && pending.source === list.source}
          disabled={pending !== undefined}
          onClick={() => onReplayAll(list.source)}
        >
          {t("replayAll")}
        </Button>
      )}
    </header>
  );
}

/**
 * One queue's failed jobs: a titled section, its entries as a ruled list (a list rather than a table, so a phone
 * gets the same rows stacked instead of a squeezed grid). A source that could not be read says so and never claims
 * "no failed jobs"; core's chat runs show the note in place of a Replay button.
 */
export function DeadLetterTable({ list, pending, onReplay, onReplayAll, onDiscard }: Props) {
  const t = useTranslations("jobs");
  const headingId = useId();
  const showCoreNote = list.status === "ok" && list.entries.some((entry) => !entry.replayable);
  return (
    <section aria-labelledby={headingId} className="border-divider border-b py-6 first:pt-0 last:border-b-0">
      <SourceHeader list={list} pending={pending} onReplayAll={onReplayAll} headingId={headingId} />
      {showCoreNote && <p className="text-muted-foreground max-w-copy mb-3 text-sm">{t("coreNote")}</p>}
      <SourceBody
        list={list}
        busyEntry={pending?.kind === "entry" ? pending.entryId : undefined}
        onReplay={onReplay}
        onDiscard={onDiscard}
      />
    </section>
  );
}
