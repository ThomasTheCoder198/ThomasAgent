/** Money typed by a person: a dot or a comma, never a sign, never an exponent. */
const AMOUNT = /^(?:\d+(?:\.\d*)?|\.\d+)$/;
const SCALE = 1_000_000;

export type UsdProblem = "required" | "invalid" | "tooSmall" | "serverRejected";
export type UsdResult = { ok: true; value: number } | { ok: false; problem: UsdProblem };

type Bounds = { min: number };

/** Compared at the ledger's six decimals, so `5 + 0.01` and a typed `5.01` are the same amount. */
const atScale = (usd: number) => Math.round(usd * SCALE);

export type OptionalUsdResult = { ok: true; value: number | null } | { ok: false; problem: UsdProblem };

/** An org cap may be left empty: empty means "no org cap" (sent as null), never a zero budget. */
export function validateOptionalUsd(raw: string, bounds: Bounds): OptionalUsdResult {
  return raw.trim() === "" ? { ok: true, value: null } : validateUsd(raw, bounds);
}

/** Frontend validation for a cap or a raise; core's `VALIDATION_FAILED` stays the authority. */
export function validateUsd(raw: string, { min }: Bounds): UsdResult {
  const text = raw.trim().replace(",", ".");
  if (text === "") return { ok: false, problem: "required" };
  if (!AMOUNT.test(text)) return { ok: false, problem: "invalid" };
  const value = Number(text);
  if (!Number.isFinite(value)) return { ok: false, problem: "invalid" };
  if (atScale(value) < atScale(min)) return { ok: false, problem: "tooSmall" };
  return { ok: true, value };
}
