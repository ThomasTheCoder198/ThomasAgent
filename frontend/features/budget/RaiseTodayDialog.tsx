"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { Field, RequiredLegend } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Locale } from "@/i18n/config";
import { formatCost } from "@/lib/format";
import { useNotify } from "@/lib/useNotify";

import { raiseOrgToday, raiseToday } from "./api";
import { RAISE_MIN_STEP_USD, RAISE_SUGGESTED_STEP_USD } from "./contract";
import { validateUsd } from "./usd-input";
import { rejectedBudgetFields } from "./validation-fields";

const DECIMALS = 6;

type Props = {
  /** The cap that refused the send: today's new cap must beat it. */
  effectiveDailyUsd: number;
  /** Set to raise this org's own cap (M6 6.2-5); absent raises the platform cap. */
  orgId?: string;
  /** Called after core accepted the raise, so the caller can let the user send again. */
  onRaised: () => void;
  onOpenChange: (open: boolean) => void;
  /** Where focus goes when the dialog closes: the button that opened it is gone once the raise is accepted. */
  returnFocusRef?: RefObject<HTMLElement | null>;
};

/** D1: raising stores an override for the current UTC day only; core refuses anything not above the cap in force. */
export function RaiseTodayDialog({
  effectiveDailyUsd,
  orgId,
  onRaised,
  onOpenChange,
  returnFocusRef,
}: Props) {
  const t = useTranslations("budget");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const min = effectiveDailyUsd + RAISE_MIN_STEP_USD;
  const [raw, setRaw] = useState(() =>
    String(Number((effectiveDailyUsd + RAISE_SUGGESTED_STEP_USD).toFixed(DECIMALS))),
  );
  const [pending, setPending] = useState(false);
  const [serverRejected, setServerRejected] = useState(false);
  const result = validateUsd(raw, { min });
  const messages = {
    required: t("errors.required"),
    invalid: t("errors.invalid"),
    tooSmall: t("raiseTooSmall", { min: formatCost(min, locale) }),
    serverRejected: t("errors.serverRejected"),
  };

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!result.ok || pending) return;
    setPending(true);
    try {
      const next = orgId
        ? await raiseOrgToday(orgId, result.value, locale)
        : await raiseToday(result.value, locale);
      notify.success(t("raised", { amount: formatCost(next.effectiveDailyUsd ?? result.value, locale) }));
      onOpenChange(false);
      onRaised();
    } catch (err) {
      if (rejectedBudgetFields(err).has("daily")) setServerRejected(true);
      notify.error(err);
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent returnFocusRef={returnFocusRef}>
        <DialogHeading title={t("raiseTitle")} description={t("raiseBody")} />
        <form onSubmit={(event) => void submit(event)} className="flex flex-col gap-4">
          <Field
            label={t("raiseLabel")}
            required
            hint={t("raiseHint", { cap: formatCost(effectiveDailyUsd, locale) })}
            error={
              result.ok ? (serverRejected ? messages.serverRejected : undefined) : messages[result.problem]
            }
          >
            {(control) => (
              <Input
                {...control}
                type="text"
                inputMode="decimal"
                autoComplete="off"
                autoFocus
                placeholder={t("raisePlaceholder")}
                className="tabular"
                value={raw}
                onChange={(event) => {
                  setServerRejected(false);
                  setRaw(event.target.value);
                }}
              />
            )}
          </Field>
          <RequiredLegend>{common("requiredLegend")}</RequiredLegend>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="ghost">
                {common("cancel")}
              </Button>
            </DialogClose>
            <Button type="submit" disabled={!result.ok} pending={pending}>
              {t("raiseConfirm")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
