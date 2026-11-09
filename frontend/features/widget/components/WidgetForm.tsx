"use client";

import { useLocale, useTranslations } from "next-intl";

import { Field, SwitchField } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Textarea } from "@/components/ui/Textarea";
import { formatCost } from "@/lib/format";

import { WIDGET_ACCENT_PATTERN, WIDGET_MAX_GREETING_RUNES } from "../contract";
import type { WidgetDraft } from "../useWidgetDraft";
import { OriginsField } from "./OriginsField";

type SectionProps = { draft: WidgetDraft };

function StatusAndOrigins({ draft, todaySpendUsd }: SectionProps & { todaySpendUsd: number }) {
  const t = useTranslations("widget");
  const locale = useLocale();
  const { fields, serverErrors, edit } = draft;
  const noOrigins = fields.origins.length === 0;
  return (
    <>
      <SettingsSection index={0} title={t("statusTitle")} hint={t("statusHint")}>
        <div className="flex max-w-2xl flex-col gap-3">
          <SwitchField
            label={t("enabledLabel")}
            hint={noOrigins ? t("enabledNeedsOrigin") : t("enabledHint")}
            checked={fields.enabled}
            disabled={noOrigins}
            onCheckedChange={(enabled) => edit({ enabled })}
          />
          <p className="tabular text-muted-foreground text-xs">
            {t("spendToday", { amount: formatCost(todaySpendUsd, locale) })}
          </p>
        </div>
      </SettingsSection>
      <SettingsSection index={1} title={t("originsTitle")} hint={t("originsHint")}>
        <div className="max-w-2xl">
          <OriginsField
            origins={fields.origins}
            onChange={draft.setOrigins}
            canAdd={draft.canAddOrigin}
            rejectedIndex={serverErrors.originIndex}
            tooMany={serverErrors.fields.has("origins")}
          />
        </div>
      </SettingsSection>
    </>
  );
}

function Appearance({ draft }: SectionProps) {
  const t = useTranslations("widget");
  const { fields, problems, serverErrors, edit } = draft;
  const accent = fields.accent.trim();
  const locales = [
    { value: "vi" as const, label: t("locales.vi") },
    { value: "en" as const, label: t("locales.en") },
  ];
  return (
    <SettingsSection index={2} title={t("appearanceTitle")} hint={t("appearanceHint")}>
      <div className="flex max-w-2xl flex-col gap-5">
        <Field
          label={t("greetingLabel")}
          hint={t("greetingHint")}
          error={problems.greeting || serverErrors.fields.has("greeting") ? t("greetingTooLong") : undefined}
          footer={`${[...fields.greeting].length}/${WIDGET_MAX_GREETING_RUNES}`}
        >
          {(control) => (
            <Textarea
              {...control}
              rows={3}
              value={fields.greeting}
              onChange={(event) => edit({ greeting: event.target.value }, ["greeting"])}
            />
          )}
        </Field>
        <Field
          label={t("accentLabel")}
          hint={t("accentHint")}
          error={problems.accent || serverErrors.fields.has("accent") ? t("accentInvalid") : undefined}
        >
          {(control) => (
            <div className="flex items-center gap-3">
              <Input
                {...control}
                autoComplete="off"
                spellCheck={false}
                placeholder="#2f5d50"
                className="tabular max-w-48"
                value={fields.accent}
                onChange={(event) => edit({ accent: event.target.value }, ["accent"])}
              />
              <span
                aria-hidden
                className="border-border size-10 shrink-0 rounded-sm border"
                style={{ backgroundColor: WIDGET_ACCENT_PATTERN.test(accent) ? accent : "transparent" }}
              />
            </div>
          )}
        </Field>
        <SegmentedChoice
          legend={t("localeLabel")}
          value={fields.locale}
          options={locales}
          onChange={(locale) => edit({ locale })}
          className="self-start"
        />
      </div>
    </SettingsSection>
  );
}

function Visitors({ draft }: SectionProps) {
  const t = useTranslations("widget");
  const { fields, edit } = draft;
  const citation = [
    { value: "snippet" as const, label: t("citation.snippet") },
    { value: "viewer" as const, label: t("citation.viewer") },
  ];
  const identity = [
    { value: "off" as const, label: t("identity.off") },
    { value: "optional" as const, label: t("identity.optional") },
    { value: "required" as const, label: t("identity.required") },
  ];
  const citationHint = { snippet: t("citationHint.snippet"), viewer: t("citationHint.viewer") };
  const identityHint = {
    off: t("identityHint.off"),
    optional: t("identityHint.optional"),
    required: t("identityHint.required"),
  };
  return (
    <SettingsSection index={3} title={t("visitorsTitle")} hint={t("visitorsHint")}>
      <div className="flex max-w-2xl flex-col gap-5">
        <div className="flex flex-col gap-2">
          <SegmentedChoice
            legend={t("citationLegend")}
            value={fields.citation}
            options={citation}
            onChange={(value) => edit({ citation: value })}
            className="self-start"
          />
          <p className="text-muted-foreground text-caption">{citationHint[fields.citation]}</p>
        </div>
        <div className="flex flex-col gap-2">
          <SegmentedChoice
            legend={t("identityLegend")}
            value={fields.identity}
            options={identity}
            onChange={(value) => edit({ identity: value })}
            className="self-start"
          />
          <p className="text-muted-foreground text-caption">{identityHint[fields.identity]}</p>
        </div>
      </div>
    </SettingsSection>
  );
}

function Limits({ draft }: SectionProps) {
  const t = useTranslations("widget");
  const { fields, problems, serverErrors, edit } = draft;
  const capText = (problem: string | undefined, rejected: boolean) => {
    if (problem === "tooSmall") return t("capErrors.tooSmall");
    if (problem) return t("capErrors.invalid");
    return rejected ? t("capErrors.serverRejected") : undefined;
  };
  return (
    <SettingsSection index={4} title={t("limitsTitle")} hint={t("limitsHint")}>
      <div className="grid max-w-2xl items-start gap-4 sm:grid-cols-3">
        <Field
          label={t("dailyLabel")}
          hint={t("dailyHint")}
          error={capText(problems.daily, serverErrors.fields.has("daily"))}
        >
          {(control) => (
            <Input
              {...control}
              inputMode="decimal"
              autoComplete="off"
              placeholder={t("noCap")}
              className="tabular"
              value={fields.daily}
              onChange={(event) => edit({ daily: event.target.value }, ["daily"])}
            />
          )}
        </Field>
        <Field
          label={t("visitorLabel")}
          hint={t("visitorHint")}
          error={capText(problems.visitor, serverErrors.fields.has("visitor"))}
        >
          {(control) => (
            <Input
              {...control}
              inputMode="decimal"
              autoComplete="off"
              placeholder={t("noCap")}
              className="tabular"
              value={fields.visitor}
              onChange={(event) => edit({ visitor: event.target.value }, ["visitor"])}
            />
          )}
        </Field>
        <Field
          label={t("retentionLabel")}
          hint={t("retentionHint")}
          error={
            problems.retention || serverErrors.fields.has("retention")
              ? t("retentionErrors.range")
              : undefined
          }
        >
          {(control) => (
            <Input
              {...control}
              inputMode="numeric"
              autoComplete="off"
              className="tabular"
              value={fields.retention}
              onChange={(event) => edit({ retention: event.target.value }, ["retention"])}
            />
          )}
        </Field>
      </div>
    </SettingsSection>
  );
}

/** Settings rows, in the order an operator works: switch on, who may embed, how it looks, what it shows, what it may cost. */
export function WidgetForm({ draft, todaySpendUsd }: SectionProps & { todaySpendUsd: number }) {
  return (
    <>
      <StatusAndOrigins draft={draft} todaySpendUsd={todaySpendUsd} />
      <Appearance draft={draft} />
      <Visitors draft={draft} />
      <Limits draft={draft} />
    </>
  );
}
