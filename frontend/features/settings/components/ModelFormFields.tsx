"use client";

import { useTranslations } from "next-intl";
import { Field, SwitchField } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Provider } from "@/features/registry/types";
import {
  MANUAL_CAPABILITIES,
  MODEL_NUMBER_FIELDS,
  type ModelFields,
  type ModelProblems,
  type ModelField,
} from "../model-form";

export function ModelFormFields({
  fields,
  onChange,
  problems,
  provider,
  refReadOnly = false,
}: {
  fields: ModelFields;
  onChange: (next: Partial<ModelFields>) => void;
  problems: ModelProblems;
  provider: Provider;
  /** The model ref identifies the stored row, so an edit shows it but never changes it. */
  refReadOnly?: boolean;
}) {
  const t = useTranslations("settings");
  const problemText = (field: ModelField) =>
    problems[field] ? t(problems[field] === "required" ? "fieldRequired" : "fieldInvalid") : undefined;
  return (
    <>
      {(["modelRef", "displayName"] as const).map((field) => (
        <Field key={field} label={t(field)} error={problemText(field)}>
          {(control) => (
            <Input
              {...control}
              value={fields[field]}
              onChange={(event) => onChange({ [field]: event.target.value })}
              required={field === "modelRef"}
              readOnly={refReadOnly && field === "modelRef"}
              autoComplete="off"
            />
          )}
        </Field>
      ))}
      <Field
        label={t("modelCapabilities")}
        error={problemText("capabilities")}
        hint={t("decisionProviderHint")}
      >
        {(control) => (
          <div
            {...control}
            role="group"
            aria-label={t("modelCapabilities")}
            className="grid grid-cols-2 gap-3"
          >
            {MANUAL_CAPABILITIES.map((capability) => (
              <SwitchField
                key={capability}
                label={capability}
                disabled={capability === "decision" && provider.kind !== "openrouter"}
                checked={fields.capabilities.includes(capability)}
                onCheckedChange={(on) =>
                  onChange({
                    capabilities: on
                      ? [...fields.capabilities, capability]
                      : fields.capabilities.filter((item) => item !== capability),
                  })
                }
              />
            ))}
          </div>
        )}
      </Field>
      <p className="text-muted-foreground text-caption">{t("modelMetadataHint")}</p>
      <div className="grid gap-4 sm:grid-cols-2">
        {MODEL_NUMBER_FIELDS.map((field) => (
          <Field
            key={field}
            label={t(field)}
            error={problemText(field)}
            className={field === "contextWindow" ? "sm:col-span-2" : undefined}
          >
            {(control) => (
              <Input
                {...control}
                type="number"
                inputMode={field === "contextWindow" ? "numeric" : "decimal"}
                min={field === "contextWindow" ? 1 : 0}
                step={field === "contextWindow" ? 1 : "any"}
                value={fields[field]}
                onChange={(event) => onChange({ [field]: event.target.value })}
              />
            )}
          </Field>
        ))}
      </div>
    </>
  );
}
