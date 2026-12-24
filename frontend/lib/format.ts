/** Locale-aware numerals for the mono measurements: durations, tokens, cost, percentages. */
const MS_PER_SECOND = 1000;
const COST_MIN_DIGITS = 2;
const COST_DIGITS = 4;
/** The ledger stores `numeric(14,6)`: the finest cost a call can have. */
export const LEDGER_COST_DIGITS = 6;
const SCORE_DIGITS = 2;
const SMALL_PERCENT = 10;
export const PERCENT = 100;

export function formatSeconds(ms: number, locale: string): string {
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(
    ms / MS_PER_SECOND,
  );
}

export function formatTokens(count: number, locale: string): string {
  return new Intl.NumberFormat(locale).format(count);
}

/** Money in the UI (M4.1): two to four decimals, so a $0.0061 run is not rounded to a cent. */
export function formatCost(usd: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: COST_MIN_DIGITS,
    maximumFractionDigits: COST_DIGITS,
  }).format(usd);
}

/**
 * A single call's cost at the ledger's own precision. One cheap call costs a fraction of a cent, which `formatCost`
 * would round to a confident $0.00; the Inspector shows each step, so it keeps the digits. A priced zero is written
 * at the ledger's full precision too, so it reads as a figure of the same kind as its neighbours, not a cent amount.
 */
export function formatCostExact(usd: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: usd === 0 ? LEDGER_COST_DIGITS : COST_MIN_DIGITS,
    maximumFractionDigits: LEDGER_COST_DIGITS,
  }).format(usd);
}

/** A retrieval score (0 to 1) as two decimals, with the locale's decimal separator. */
export function formatScore(score: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: SCORE_DIGITS,
    maximumFractionDigits: SCORE_DIGITS,
  }).format(score);
}

/** A name's first code point, upper-cased: slice(0, 1) would split a surrogate pair into a broken glyph. */
export const initialOf = (name: string) => ([...name][0] ?? "").toUpperCase();

const BYTE_STEP = 1024;
const BYTE_UNITS = ["byte", "kilobyte", "megabyte", "gigabyte"] as const;

/** File sizes in the largest unit that keeps the number ≥ 1, with the locale's unit names and decimals. */
export function formatBytes(bytes: number, locale: string): string {
  let value = bytes;
  let unit = 0;
  while (value >= BYTE_STEP && unit < BYTE_UNITS.length - 1) {
    value /= BYTE_STEP;
    unit += 1;
  }
  return new Intl.NumberFormat(locale, {
    style: "unit",
    unit: BYTE_UNITS[unit],
    unitDisplay: "short",
    maximumFractionDigits: 1,
  }).format(value);
}

export function formatDateTime(iso: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));
}

/** Below 10% one decimal still moves when a message lands; above it, whole points read cleaner. */
export function formatPercent(ratio: number, locale: string): string {
  const percent = ratio * PERCENT;
  return new Intl.NumberFormat(locale, { maximumFractionDigits: percent < SMALL_PERCENT ? 1 : 0 }).format(
    percent,
  );
}
