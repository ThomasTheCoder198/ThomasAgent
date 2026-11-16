"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { Field } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/Select";
import { fieldErrors } from "@/features/tools/format";
import { UnitInput } from "@/features/widget/components/UnitInput";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import type { McpKey, McpKeyCreated } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { createMcpKey, updateMcpKey } from "../api";
import { MCP_EXPIRY_DAYS, MCP_RATE_MAX } from "../contract";
import {
  draftOfKey,
  emptyDraft,
  hasErrors,
  serverFieldErrors,
  toInput,
  toPatch,
  validateKeyDraft,
  type ExpiryChoice,
  type FieldErrors,
  type KeyDraft,
  type KeyProblem,
} from "../draft";

type Props = {
  orgId: string;
  agentId: string;
  /** The key being edited; absent to create one. */
  editing?: McpKey;
  onClose: () => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
  onCreated: (created: McpKeyCreated) => void;
  onUpdated: (key: McpKey) => void;
};

const EXPIRY_CHOICES: readonly ExpiryChoice[] = [
  "never",
  ...MCP_EXPIRY_DAYS.map(String),
  "date",
] as ExpiryChoice[];

const problemKey = (problem: KeyProblem) => `problem.${problem}` as const;

type ExpiryProps = {
  draft: KeyDraft;
  problem?: KeyProblem;
  onChange: (next: Partial<KeyDraft>) => void;
};

/** The expiry choice and, for "pick a date", the date field; an expiry problem shows under whichever is last. */
function ExpiryFields({ draft, problem, onChange }: ExpiryProps) {
  const t = useTranslations("mcpServer");
  const message = problem ? t(problemKey(problem)) : undefined;
  return (
    <>
      <Field label={t("fieldExpiry")} error={draft.expiry === "date" ? undefined : message}>
        {(control) => (
          <Select value={draft.expiry} onValueChange={(next) => onChange({ expiry: next as ExpiryChoice })}>
            <SelectTrigger {...control} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {EXPIRY_CHOICES.map((choice) => (
                <SelectItem key={choice} value={choice}>
                  {t(`expiry.${choice}` as const, { days: Number(choice) })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </Field>
      {draft.expiry === "date" && (
        <Field label={t("fieldDate")} required error={message}>
          {(control) => (
            <Input
              {...control}
              type="date"
              value={draft.date}
              onChange={(e) => onChange({ date: e.target.value })}
            />
          )}
        </Field>
      )}
    </>
  );
}

/** The create / edit form. Mounted only while open, so each opening starts from a fresh draft. */
export function KeyDialog({ orgId, agentId, editing, onClose, returnFocusRef, onCreated, onUpdated }: Props) {
  const t = useTranslations("mcpServer");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [draft, setDraft] = useState<KeyDraft>(() => (editing ? draftOfKey(editing) : emptyDraft));
  const [errors, setErrors] = useState<FieldErrors>({});
  const [pending, setPending] = useState(false);
  const patch = (next: Partial<KeyDraft>) => {
    setDraft((d) => ({ ...d, ...next }));
    setErrors({});
  };
  const text = (field: keyof FieldErrors) => {
    const problem = errors[field];
    return problem ? t(problemKey(problem)) : undefined;
  };

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const found = validateKeyDraft(draft, new Date(), editing?.expiresAt);
    setErrors(found);
    if (hasErrors(found)) return;
    setPending(true);
    try {
      if (editing) {
        onUpdated(await updateMcpKey(orgId, agentId, editing.id, toPatch(draft, editing), locale));
        notify.success(t("toast.updated"));
      } else {
        onCreated(await createMcpKey(orgId, agentId, toInput(draft), locale));
        notify.success(t("toast.created"));
      }
      onClose();
    } catch (error) {
      const taken = error instanceof ApiError && error.code === ErrorCode.MCP_KEY_NAME_CONFLICT;
      setErrors(taken ? { name: "taken" } : serverFieldErrors(fieldErrors(error)));
      notify.error(error);
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent returnFocusRef={returnFocusRef} className="max-h-(--layer-height) overflow-y-auto">
        <DialogHeading
          title={editing ? t("editTitle") : t("createTitle")}
          description={editing ? undefined : t("createHint")}
        />
        <form onSubmit={(e) => void submit(e)} noValidate className="flex min-w-0 flex-col gap-4">
          <Field label={t("fieldName")} required error={text("name")}>
            {(control) => (
              <Input
                {...control}
                value={draft.name}
                onChange={(e) => patch({ name: e.target.value })}
                placeholder={t("fieldNamePlaceholder")}
                autoComplete="off"
                autoFocus
              />
            )}
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label={t("fieldRate")}
              error={text("rate")}
              hint={t("fieldRateHint", { max: MCP_RATE_MAX })}
            >
              {(control) => (
                <Input
                  {...control}
                  inputMode="numeric"
                  value={draft.rate}
                  onChange={(e) => patch({ rate: e.target.value })}
                  placeholder={t("ratePlaceholder")}
                  autoComplete="off"
                />
              )}
            </Field>
            <Field label={t("fieldCap")} error={text("cap")} hint={t("fieldCapHint")}>
              {(control) => (
                <UnitInput
                  {...control}
                  unit="USD"
                  inputMode="decimal"
                  value={draft.cap}
                  onChange={(e) => patch({ cap: e.target.value })}
                  placeholder={t("noCap")}
                  autoComplete="off"
                />
              )}
            </Field>
          </div>
          <ExpiryFields draft={draft} problem={errors.expiresAt} onChange={patch} />
          <DialogFooter>
            <Button type="button" variant="ghost" disabled={pending} onClick={onClose}>
              {common("cancel")}
            </Button>
            <Button type="submit" pending={pending}>
              {editing ? t("save") : t("create")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
