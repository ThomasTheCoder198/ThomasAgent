import { validateOptionalUsd, type OptionalUsdResult, type UsdProblem } from "@/features/budget/usd-input";
import { ApiError } from "@/lib/api/client";
import type { Widget, WidgetInput } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";

import {
  WIDGET_ACCENT_PATTERN,
  WIDGET_CAP_MIN_USD,
  WIDGET_CAP_MAX_USD,
  WIDGET_MAX_GREETING_RUNES,
  WIDGET_RETENTION_MAX_DAYS,
  WIDGET_RETENTION_MIN_DAYS,
} from "./contract";

/** The form's view state: text as typed, never the transport DTO. */
export type WidgetFields = {
  enabled: boolean;
  origins: string[];
  citation: Widget["citationVisibility"];
  identity: Widget["identityForm"];
  greeting: string;
  accent: string;
  locale: Widget["locale"];
  daily: string;
  visitor: string;
  retention: string;
};

export type FieldKey = "greeting" | "accent" | "daily" | "visitor" | "retention" | "origins";
export type WidgetProblems = {
  greeting?: "tooLong";
  accent?: "invalid";
  daily?: UsdProblem;
  visitor?: UsdProblem;
  retention?: "range";
};

export const fieldsOf = (w: Widget): WidgetFields => ({
  enabled: w.enabled,
  origins: [...w.allowedOrigins],
  citation: w.citationVisibility,
  identity: w.identityForm,
  greeting: w.greeting,
  accent: w.accentColor ?? "",
  locale: w.locale,
  daily: w.dailyUsd === null ? "" : String(w.dailyUsd),
  visitor: w.visitorDailyUsd === null ? "" : String(w.visitorDailyUsd),
  retention: String(w.retentionDays),
});

const CAP_BOUNDS = { min: WIDGET_CAP_MIN_USD };
function validateCap(raw: string): OptionalUsdResult {
  const result = validateOptionalUsd(raw, CAP_BOUNDS);
  return result.ok && result.value !== null && result.value > WIDGET_CAP_MAX_USD
    ? { ok: false, problem: "invalid" }
    : result;
}
const runes = (text: string) => [...text].length;
const INTEGER = /^\d+$/;

function retentionOf(raw: string): { ok: true; value: number } | { ok: false } {
  const text = raw.trim();
  if (!INTEGER.test(text)) return { ok: false };
  const value = Number(text);
  return value >= WIDGET_RETENTION_MIN_DAYS && value <= WIDGET_RETENTION_MAX_DAYS
    ? { ok: true, value }
    : { ok: false };
}

const capProblem = (result: OptionalUsdResult): UsdProblem | undefined =>
  result.ok ? undefined : result.problem;

/** Frontend validation; core's answer stays the authority (`serverErrors` below). */
export function problemsOf(fields: WidgetFields): WidgetProblems {
  const accent = fields.accent.trim();
  return {
    greeting: runes(fields.greeting.trim()) > WIDGET_MAX_GREETING_RUNES ? "tooLong" : undefined,
    accent: accent !== "" && !WIDGET_ACCENT_PATTERN.test(accent) ? "invalid" : undefined,
    daily: capProblem(validateCap(fields.daily)),
    visitor: capProblem(validateCap(fields.visitor)),
    retention: retentionOf(fields.retention).ok ? undefined : "range",
  };
}

export const isValid = (problems: WidgetProblems) => Object.values(problems).every((p) => p === undefined);

/** The saved/edited comparison: values as core would store them, so "5.0" is not an edit of 5. */
function canonical(fields: WidgetFields) {
  const cap = (raw: string) => {
    const result = validateCap(raw);
    return result.ok ? result.value : raw;
  };
  const retention = retentionOf(fields.retention);
  return JSON.stringify({
    ...fields,
    greeting: fields.greeting.trim(),
    accent: fields.accent.trim().toLowerCase(),
    daily: cap(fields.daily),
    visitor: cap(fields.visitor),
    retention: retention.ok ? retention.value : fields.retention,
  });
}

export const sameFields = (a: WidgetFields, b: WidgetFields) => canonical(a) === canonical(b);

/** Only called for valid fields. A cleared cap is `null` (no cap), never zero. */
export function inputOf(fields: WidgetFields): WidgetInput {
  const cap = (raw: string) => {
    const result = validateCap(raw);
    return result.ok ? result.value : null;
  };
  const retention = retentionOf(fields.retention);
  const accent = fields.accent.trim().toLowerCase();
  return {
    enabled: fields.enabled,
    allowedOrigins: fields.origins,
    citationVisibility: fields.citation,
    identityForm: fields.identity,
    greeting: fields.greeting.trim(),
    accentColor: accent === "" ? null : accent,
    locale: fields.locale,
    dailyUsd: cap(fields.daily),
    visitorDailyUsd: cap(fields.visitor),
    retentionDays: retention.ok ? retention.value : undefined,
  };
}

/** What a brand-new widget starts as: off, nobody allowed, the operator's UI language. */
export const defaultInput = (locale: Widget["locale"]): WidgetInput => ({
  enabled: false,
  allowedOrigins: [],
  citationVisibility: "snippet",
  identityForm: "off",
  greeting: "",
  accentColor: null,
  locale,
  dailyUsd: null,
  visitorDailyUsd: null,
});

export type ServerErrors = { fields: Set<FieldKey>; originIndex?: number };

const FIELD_FOR_CORE: Record<string, FieldKey | undefined> = {
  greeting: "greeting",
  accentColor: "accent",
  dailyUsd: "daily",
  visitorDailyUsd: "visitor",
  retentionDays: "retention",
  allowedOrigins: "origins",
};

const coreFieldOf = (item: unknown): FieldKey | undefined =>
  item && typeof item === "object" && "field" in item ? FIELD_FOR_CORE[String(item.field)] : undefined;

/** Core names the field in `VALIDATION_FAILED` and the origin's index in `WIDGET_ORIGIN_INVALID`. */
export function serverErrorsOf(error: unknown): ServerErrors {
  const none: ServerErrors = { fields: new Set() };
  if (!(error instanceof ApiError)) return none;
  if (error.code === ErrorCode.WIDGET_ORIGIN_INVALID) {
    const index = error.details?.origin;
    return typeof index === "number" ? { fields: new Set(), originIndex: index } : none;
  }
  const items: unknown = error.code === ErrorCode.VALIDATION_FAILED ? error.details?.fields : undefined;
  if (!Array.isArray(items)) return none;
  const named = items.map(coreFieldOf).filter((field) => field !== undefined);
  return { fields: new Set(named) };
}
