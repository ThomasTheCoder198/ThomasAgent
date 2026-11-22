"use client";

import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import { Field, SwitchField } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Model, ModelEditableField, Provider } from "@/features/registry/types";
import {
  MANUAL_CAPABILITIES,
  MODEL_NUMBER_FIELDS,
  type ModelFields,
  type ModelProblems,
  type ModelField,
} from "../model-form";

/** Example values for the number inputs; they show the expected format, not a default. */
const NUMBER_PLACEHOLDERS = {
  contextWindow: "128000",
  inputPricePerMTok: "3",
  outputPricePerMTok: "15",
} as const;

/** Set when editing a synced model: which fields the operator changed and how to restore the provider's value. */
export type EditedState = {
  model: Pick<Model, "editedFields" | "providerValues">;
  resetting: boolean;
  onReset: (field: ModelEditableField) => void;
};

function providerValueText(
  field: ModelEditableField,
  values: NonNullable<Model["providerValues"]>,
  unknown: string,
): string {
  const value = values[field];
  if (Array.isArray(value)) return value.join(", ") || unknown;
  return value === undefined || value === null || value === "" ? unknown : String(value);
}

/** Marks an operator-edited field of a synced model and offers to restore the provider's value. */
function EditedNote({ field, edited }: { field: ModelEditableField; edited: EditedState }) {
  const t = useTranslations("settings");
  const values = edited.model.providerValues;
  if (!edited.model.editedFields?.includes(field)) return null;
  const canReset = values !== undefined && (field !== "capabilities" || !!values.capabilities?.length);
  return (
    <p
      data-testid={`edited-${field}`}
      className="text-muted-foreground text-caption flex flex-wrap items-center gap-x-2"
    >
      <span className="text-foreground font-medium">{t("fieldEdited")}</span>
      {canReset && (
        <>
          <span>
            {t("providerValueIs", { value: providerValueText(field, values, t("providerValueUnknown")) })}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={edited.resetting}
            onClick={() => edited.onReset(field)}
          >
            {t("resetToProvider")}
          </Button>
        </>
      )}
    </p>
  );
}

export function ModelFormFields({
  fields,
  onChange,
  problems,
  provider,
  refReadOnly = false,
  edited,
}: {
  fields: ModelFields;
  onChange: (next: Partial<ModelFields>) => void;
  problems: ModelProblems;
  provider: Provider;
  /** The model ref identifies the stored row, so an edit shows it but never changes it. */
  refReadOnly?: boolean;
  edited?: EditedState;
}) {
  const t = useTranslations("settings");
  const problemText = (field: ModelField) =>
    problems[field] ? t(problems[field] === "required" ? "fieldRequired" : "fieldInvalid") : undefined;
  const placeholders = { modelRef: t("modelRefExample"), displayName: t("displayNameExample") };
  return (
    <>
      {(["modelRef", "displayName"] as const).map((field) => (
        <Field key={field} label={t(field)} error={problemText(field)} required={field === "modelRef"}>
          {(control) => (
            <>
              <Input
                {...control}
                value={fields[field]}
                onChange={(event) => onChange({ [field]: event.target.value })}
                placeholder={placeholders[field]}
                readOnly={refReadOnly && field === "modelRef"}
                autoComplete="off"
              />
              {edited && field === "displayName" && <EditedNote field={field} edited={edited} />}
            </>
          )}
        </Field>
      ))}
      <Field
        label={t("modelCapabilities")}
        error={problemText("capabilities")}
        hint={t("decisionProviderHint")}
      >
        {(control) => (
          <>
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
            {edited && <EditedNote field="capabilities" edited={edited} />}
          </>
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
              <>
                <Input
                  {...control}
                  type="number"
                  inputMode={field === "contextWindow" ? "numeric" : "decimal"}
                  min={field === "contextWindow" ? 1 : 0}
                  step={field === "contextWindow" ? 1 : "any"}
                  placeholder={NUMBER_PLACEHOLDERS[field]}
                  value={fields[field]}
                  onChange={(event) => onChange({ [field]: event.target.value })}
                />
                {edited && <EditedNote field={field} edited={edited} />}
              </>
            )}
          </Field>
        ))}
      </div>
    </>
  );
}
