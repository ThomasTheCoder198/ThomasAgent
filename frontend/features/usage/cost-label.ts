import { formatCost } from "@/lib/format";

/** Shown where a figure does not apply: a day or row with no calls has no cost to state. */
export const NO_FIGURE = "–";

/**
 * A cost cell. The usage rows coalesce an unknown cost to 0 (R3), and only the summary's `unpricedCalls` says some
 * calls had none, so a zero beside unpriced calls cannot be told apart from "free". It reads as unknown then, and
 * never as a confident $0.00. A row without calls has nothing to price.
 */
export function costLabel(
  row: { costUsd: number; calls: number },
  unpricedCalls: number,
  locale: string,
  unknownText: string,
): string {
  if (row.calls === 0) return NO_FIGURE;
  if (row.costUsd === 0 && unpricedCalls > 0) return unknownText;
  return formatCost(row.costUsd, locale);
}
