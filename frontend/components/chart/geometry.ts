/** Pure geometry for the hand-drawn bar charts: scale, ticks, label spacing and the bar outline. */

/** Marks stay thin (dataviz): a bar never fills its slot, and never grows past this. */
const MAX_BAR_PX = 24;
/** The surface gap that separates touching bars. */
const BAR_GAP_PX = 2;
/** The rounded data end; the baseline end stays square. */
const BAR_RADIUS_PX = 4;
/** Room an x label needs, so labels are thinned instead of colliding. */
const X_LABEL_PX = 56;

const DECADE = 10;
// eslint-disable-next-line @typescript-eslint/no-magic-numbers -- the 1-2-5 "round number" series itself
const NICE_STEPS = [1, 2, 5, 10] as const;
/** Gridlines above the baseline: with 0 that makes the middle and the top. */
const TICK_COUNT = 2;
/** Divides a width to centre something on it. */
export const HALF = 2;

/** The smallest "round" number (1, 2 or 5 times a power of ten) at or above the largest value. */
export function niceMax(max: number): number {
  if (max <= 0) return 1;
  const exponent = Math.floor(Math.log10(max));
  const base = DECADE ** exponent;
  const step = NICE_STEPS.find((candidate) => max <= candidate * base) ?? DECADE;
  return step * base;
}

/** 0, the middle and the top: enough to read a bar without a forest of gridlines. */
export function ticksOf(top: number): number[] {
  return Array.from({ length: TICK_COUNT + 1 }, (_, index) => (top * index) / TICK_COUNT);
}

export function barWidth(slot: number): number {
  return Math.max(1, Math.min(MAX_BAR_PX, slot - BAR_GAP_PX));
}

/** Show every n-th label so neighbours keep at least `X_LABEL_PX` between them. */
export function labelEvery(slot: number): number {
  return Math.max(1, Math.ceil(X_LABEL_PX / slot));
}

/** A column from the baseline up to `y`: square at the baseline, `BAR_RADIUS_PX` rounded at the top. */
export function barPath(x: number, y: number, width: number, height: number): string {
  const r = Math.min(BAR_RADIUS_PX, width / HALF, height);
  const bottom = y + height;
  return `M${x},${bottom}V${y + r}Q${x},${y} ${x + r},${y}H${x + width - r}Q${x + width},${y} ${x + width},${y + r}V${bottom}Z`;
}
