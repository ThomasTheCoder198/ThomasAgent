"use client";

import { X } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/ui/Button";
import { Field } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";

import { validateOrigin, type OriginProblem } from "../origin";

type Props = {
  origins: string[];
  onChange: (origins: string[]) => void;
  canAdd: boolean;
  /** Index (in the list core received) of the origin it refused. */
  rejectedIndex?: number;
  /** Core refused the list as too long. */
  tooMany?: boolean;
};

/**
 * The allowlist as a list of normalized origins plus one add field. Validation mirrors core (R3) at add time, so
 * what is in the list is already what core stores; a row core still refuses carries its message from the save.
 */
export function OriginsField({ origins, onChange, canAdd, rejectedIndex, tooMany }: Props) {
  const t = useTranslations("widget");
  const [draft, setDraft] = useState("");
  const [problem, setProblem] = useState<OriginProblem | "duplicate" | undefined>();

  function add() {
    const result = validateOrigin(draft);
    if (!result.ok) return setProblem(result.problem);
    if (origins.includes(result.origin)) return setProblem("duplicate");
    onChange([...origins, result.origin]);
    setDraft("");
    setProblem(undefined);
  }

  const message = problem ? t(`originErrors.${problem}`) : tooMany ? t("originErrors.tooMany") : undefined;
  return (
    <div className="flex flex-col gap-4">
      {origins.length === 0 && <p className="text-muted-foreground text-sm">{t("originsEmpty")}</p>}
      <ul
        aria-label={t("originsTitle")}
        className="divide-border border-border divide-y border-y empty:hidden"
      >
        {origins.map((origin, index) => (
          <li key={origin} className="flex min-w-0 flex-col py-1">
            <div className="flex min-w-0 items-center justify-between gap-3">
              <code className="tabular min-w-0 text-[13px] break-all">{origin}</code>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t("originRemove", { origin })}
                onClick={() => onChange(origins.filter((o) => o !== origin))}
              >
                <X aria-hidden />
              </Button>
            </div>
            {index === rejectedIndex && (
              <p role="alert" className="text-destructive pb-2 text-[0.8125rem] font-medium">
                {t("originErrors.server")}
              </p>
            )}
          </li>
        ))}
      </ul>
      <Field label={t("originLabel")} hint={t("originHint")} error={message}>
        {(control) => (
          <div className="flex gap-2">
            <Input
              {...control}
              type="url"
              inputMode="url"
              autoComplete="off"
              placeholder={t("originPlaceholder")}
              value={draft}
              disabled={!canAdd}
              onChange={(event) => {
                setDraft(event.target.value);
                setProblem(undefined);
              }}
              onKeyDown={(event) => {
                if (event.key !== "Enter") return;
                event.preventDefault();
                add();
              }}
            />
            <Button variant="outline" onClick={add} disabled={!canAdd}>
              {t("originAdd")}
            </Button>
          </div>
        )}
      </Field>
    </div>
  );
}
