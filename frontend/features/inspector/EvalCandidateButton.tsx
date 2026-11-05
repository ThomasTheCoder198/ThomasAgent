"use client";

import { Plus } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/ui/Button";
import { Label } from "@/components/ui/Label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/Popover";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { Textarea } from "@/components/ui/Textarea";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";

import { addEvalCandidate, EVAL_CANDIDATE_LABELS, type EvalCandidateLabel } from "./evalCandidate.api";

/** The reviewer's note is a short remark; core trims whatever arrives to CORE_EVAL_CANDIDATE_MAX_RUNES anyway. */
const NOTE_MAX_LENGTH = 500;

type Props = { orgId: string; runId: string };

/**
 * "Thêm vào eval dataset" in the run summary: the owner marks an answer good, not good or needing a look, with an
 * optional note. The button sends nothing else; core copies the turn from the stored conversation.
 */
export function EvalCandidateButton({ orgId, runId }: Props) {
  const t = useTranslations("inspector.evalCandidate");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const noteId = useId();
  const [open, setOpen] = useState(false);
  const [label, setLabel] = useState<EvalCandidateLabel | undefined>(undefined);
  const [note, setNote] = useState("");
  const [pending, setPending] = useState(false);

  async function submit() {
    if (!label) return;
    setPending(true);
    try {
      const { alreadyAdded } = await addEvalCandidate(orgId, runId, { label, note: note.trim() }, locale);
      notify.success(alreadyAdded ? t("alreadyAdded") : t("added"));
      setOpen(false);
      setLabel(undefined);
      setNote("");
    } catch (err) {
      notify.error(err);
    } finally {
      setPending(false);
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm" className="self-start">
          <Plus aria-hidden />
          {t("trigger")}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="flex w-80 max-w-(--layer-max-width) flex-col gap-4 p-4">
        <SegmentedChoice
          legend={t("labelLegend")}
          value={label}
          onChange={setLabel}
          options={EVAL_CANDIDATE_LABELS.map((value) => ({ value, label: t(`label.${value}`) }))}
        />
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={noteId} className="text-muted-foreground text-xs">
            {t("noteLabel")}
          </Label>
          <Textarea
            id={noteId}
            value={note}
            maxLength={NOTE_MAX_LENGTH}
            onChange={(event) => setNote(event.target.value)}
          />
        </div>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={() => setOpen(false)}>
            {t("cancel")}
          </Button>
          <Button size="sm" pending={pending} disabled={!label} onClick={submit}>
            {t("submit")}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
