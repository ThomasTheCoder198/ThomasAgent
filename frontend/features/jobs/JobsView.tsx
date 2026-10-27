"use client";

import { RefreshCw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import type { DeadLetter, DeadLetterSource, DeadLetterSourceList } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { discardDeadLetter, listDeadLetters, replayDeadLetters } from "./api";
import { SOURCE_LABELS } from "./contract";
import { DeadLetterTable, type PendingJob } from "./DeadLetterTable";

type Props = { orgId: string; initial: DeadLetterSourceList[] };

type Confirm = { kind: "replayAll"; source: DeadLetterSource } | { kind: "discard"; entry: DeadLetter };

/**
 * The list, its mutations and the two confirmations. After every outcome the list is read again from core, so a
 * double click or a second tab (the entry is already gone: `DEAD_LETTER_NOT_FOUND`) ends on what is really there.
 */
function useJobs(orgId: string, initial: DeadLetterSourceList[]) {
  const locale = useLocale() as Locale;
  const t = useTranslations("jobs");
  const notify = useNotify();
  const [sources, setSources] = useState(initial);
  const [pending, setPending] = useState<PendingJob | undefined>(undefined);
  const [reloading, setReloading] = useState(false);

  async function reload() {
    setReloading(true);
    try {
      setSources(await listDeadLetters(orgId, locale));
    } catch (error) {
      notify.error(error);
    } finally {
      setReloading(false);
    }
  }

  async function mutate(job: PendingJob, action: () => Promise<void>) {
    setPending(job);
    try {
      await action();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(undefined);
    }
    await reload();
  }

  const reportReplayed = ({ replayed }: { replayed: number }) => {
    if (replayed > 0) notify.success(t("replayed", { count: replayed }));
    else notify.info(t("nothingReplayed"));
  };

  return {
    sources,
    pending,
    reloading,
    reload,
    replay: (source: DeadLetterSource, entryIds: string[] | null, job: PendingJob) =>
      mutate(job, async () => reportReplayed(await replayDeadLetters(orgId, { source, entryIds }, locale))),
    discard: (entry: DeadLetter) =>
      mutate({ kind: "entry", entryId: entry.entryId }, async () => {
        await discardDeadLetter(orgId, entry.source, entry.entryId, locale);
        notify.success(t("discarded"));
      }),
  };
}

function ConfirmDialog({
  confirm,
  onCancel,
  onConfirm,
}: {
  confirm: Confirm | undefined;
  onCancel: () => void;
  onConfirm: (confirm: Confirm) => void;
}) {
  const t = useTranslations("jobs");
  const common = useTranslations("common");
  if (!confirm) return null;
  const replayAll = confirm.kind === "replayAll";
  return (
    <AlertDialog open onOpenChange={(open) => !open && onCancel()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {replayAll
              ? t("replayAllTitle", { source: t(`sources.${SOURCE_LABELS[confirm.source]}`) })
              : t("discardTitle")}
          </AlertDialogTitle>
          <AlertDialogDescription>{replayAll ? t("replayAllBody") : t("discardBody")}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{common("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            variant={replayAll ? "default" : "destructive"}
            onClick={() => onConfirm(confirm)}
          >
            {replayAll ? t("replayAll") : t("discard")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/**
 * Settings → Jobs: the org's dead letters grouped by queue (M4.2-5). Each source speaks only for itself: one that
 * could not be read shows its own error with the request id while the others stay usable. The lists are bounded in
 * core, so the page says it shows the most recent failures and never that nothing else failed.
 */
export function JobsView({ orgId, initial }: Props) {
  const t = useTranslations("jobs");
  const jobs = useJobs(orgId, initial);
  const [confirm, setConfirm] = useState<Confirm | undefined>(undefined);

  function confirmed(choice: Confirm) {
    setConfirm(undefined);
    if (choice.kind === "discard") void jobs.discard(choice.entry);
    else void jobs.replay(choice.source, null, { kind: "all", source: choice.source });
  }

  return (
    <div className="mx-auto w-full max-w-5xl px-4 pb-12 md:px-6 lg:px-8">
      <div className="mb-6 flex flex-wrap items-center gap-x-4 gap-y-2">
        <p className="text-muted-foreground max-w-[60ch] text-sm">{t("limitNote")}</p>
        <Button
          variant="outline"
          size="sm"
          className="sm:ml-auto"
          pending={jobs.reloading}
          onClick={() => void jobs.reload()}
        >
          <RefreshCw aria-hidden />
          {t("reload")}
        </Button>
      </div>
      <div aria-busy={jobs.reloading}>
        {jobs.sources.map((list) => (
          <DeadLetterTable
            key={list.source}
            list={list}
            pending={jobs.pending}
            onReplay={(entry) =>
              void jobs.replay(entry.source, [entry.entryId], { kind: "entry", entryId: entry.entryId })
            }
            onReplayAll={(source) => setConfirm({ kind: "replayAll", source })}
            onDiscard={(entry) => setConfirm({ kind: "discard", entry })}
          />
        ))}
      </div>
      <ConfirmDialog confirm={confirm} onCancel={() => setConfirm(undefined)} onConfirm={confirmed} />
    </div>
  );
}
