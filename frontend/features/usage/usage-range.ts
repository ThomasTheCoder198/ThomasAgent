/**
 * The Usage page's date range. Everything is a UTC calendar date `YYYY-MM-DD` (D3): `from` is the first day and
 * `to` the day after the last, the same half-open `[from, to)` core's API uses, so nothing is converted twice.
 */
export type UsageRange = { from: string; to: string };

export const USAGE_PRESETS = ["7d", "30d", "month"] as const;
export type UsagePreset = (typeof USAGE_PRESETS)[number];

const PRESET_DAYS = { "7d": 7, "30d": 30 } as const;
const DEFAULT_PRESET: UsagePreset = "30d";
const MS_PER_DAY = 86_400_000;
const DATE = /^\d{4}-\d{2}-\d{2}$/;
const ISO_DATE_LENGTH = 10;
const MONTH_PREFIX_LENGTH = 7;

/** The UTC date an instant (core's `day`, an RFC 3339 string) falls on. */
export const dateOf = (iso: string) => iso.slice(0, ISO_DATE_LENGTH);

/** The RFC 3339 instant a UTC date starts at. */
const startOfDay = (date: string) => `${date}T00:00:00Z`;
const toMs = (date: string) => Date.parse(startOfDay(date));
const toDate = (ms: number) => new Date(ms).toISOString().slice(0, ISO_DATE_LENGTH);
const addDays = (date: string, days: number) => toDate(toMs(date) + days * MS_PER_DAY);

/** A real calendar date, not just a string that looks like one (`2026-02-31`). */
const isDate = (value: string | undefined): value is string =>
  value !== undefined && DATE.test(value) && toDate(toMs(value)) === value;

/** Today is included, so `to` is tomorrow's midnight. */
export function presetRange(preset: UsagePreset, today: string): UsageRange {
  const to = addDays(today, 1);
  if (preset === "month") return { from: `${today.slice(0, MONTH_PREFIX_LENGTH)}-01`, to };
  return { from: addDays(to, -PRESET_DAYS[preset]), to };
}

export function presetOf(range: UsageRange, today: string): UsagePreset | undefined {
  return USAGE_PRESETS.find((preset) => {
    const candidate = presetRange(preset, today);
    return candidate.from === range.from && candidate.to === range.to;
  });
}

/** The URL's range, or the default one when it is missing, half given, malformed or backwards. Core owns the max. */
export function rangeFromParams(params: { from?: string; to?: string }, today: string): UsageRange {
  const { from, to } = params;
  if (isDate(from) && isDate(to)) {
    const days = (toMs(to) - toMs(from)) / MS_PER_DAY;
    if (days >= 1) return { from, to };
  }
  return presetRange(DEFAULT_PRESET, today);
}

/** The last day the range includes, for showing it to people. */
export const lastDayOf = (range: UsageRange) => addDays(range.to, -1);

const query = (pairs: Array<[string, string | null]>) =>
  pairs.flatMap(([key, value]) => (value ? [`${key}=${encodeURIComponent(value)}`] : [])).join("&");

/** The page's own address for a range and org filter. */
export const usageHref = (range: UsageRange, orgId: string | null) =>
  `/usage?${query([
    ["from", range.from],
    ["to", range.to],
    ["orgId", orgId],
  ])}`;

/** Core's query: RFC 3339 UTC midnights, and `orgId` only when filtering. */
export const usageQuery = (range: UsageRange, orgId: string | null) =>
  query([
    ["from", startOfDay(range.from)],
    ["to", startOfDay(range.to)],
    ["orgId", orgId],
  ]);

/** A UTC date written for people. */
export const formatDay = (date: string, locale: string, style: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(locale, { ...style, timeZone: "UTC" }).format(new Date(startOfDay(date)));

/** UTC today as a date, from the clock the server hands in. */
export const utcToday = (now: Date) => toDate(now.getTime());

/** Every day of the range, for a chart axis that shows the days nothing happened too. */
export function daysOf(range: UsageRange): string[] {
  const count = (toMs(range.to) - toMs(range.from)) / MS_PER_DAY;
  return Array.from({ length: count }, (_, index) => addDays(range.from, index));
}
