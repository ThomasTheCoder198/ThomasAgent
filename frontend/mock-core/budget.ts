import type { IncomingMessage, ServerResponse } from "node:http";

import type {
  BudgetLimits,
  BudgetRaise,
  BudgetStatus,
  OrgBudgetLimits,
  OrgBudgetStatus,
} from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { readJson, sendData, sendFieldError } from "./http.ts";
import { TODAY_COST_USD } from "./usage.ts";

const MS_PER_DAY = 86_400_000;
/** Core's `CORE_BUDGET_*` seeds (spec §9) and `CORE_BUDGET_MAX_USD`. */
const SEED = { dailyUsd: 5, runUsd: 0.5 } as const;
const MAX_USD = 1000;
const SCALE = 1_000_000;
/** How far past the cap the spend lands when a scenario uses today's budget up. */
const OVERSHOOT_USD = 0.0123;
const UNPRICED_TODAY = 3;

type State = {
  dailyUsd: number;
  runUsd: number;
  overrideUsd: number | null;
  spentUsd: number;
  /** The scenario fires once per reset, so a send after the raise goes through (the marker is still in the draft). */
  exhausted: boolean;
};

const seed = (): State => ({ ...SEED, overrideUsd: null, spentUsd: TODAY_COST_USD, exhausted: false });
let state = seed();

/** `POST /__mock/reset?budget=1`: the caps, the override and the spend back to the seed. */
export function resetBudget() {
  state = seed();
  orgStates.clear();
}

const round = (usd: number) => Math.round(usd * SCALE) / SCALE;
const effectiveCap = () => Math.max(state.dailyUsd, state.overrideUsd ?? 0);
const resetsAt = () => new Date((Math.floor(Date.now() / MS_PER_DAY) + 1) * MS_PER_DAY).toISOString();

function statusOf(): BudgetStatus {
  return {
    dailyUsd: state.dailyUsd,
    runUsd: state.runUsd,
    todayOverrideUsd: state.overrideUsd,
    effectiveDailyUsd: effectiveCap(),
    spentTodayUsd: state.spentUsd,
    unpricedCallsToday: UNPRICED_TODAY,
    resetsAt: resetsAt(),
  };
}

/** The `BUDGET_DAILY_EXCEEDED` details once today's spend has reached the cap in force, else undefined. */
export function dailyRefusal(): { spentUsd: number; limitUsd: number; resetsAt: string } | undefined {
  if (state.spentUsd < effectiveCap()) return undefined;
  return { spentUsd: state.spentUsd, limitUsd: effectiveCap(), resetsAt: resetsAt() };
}

/** The `[mock:budget-daily]` scenario: today's spend jumps just past the cap in force, once. */
export function exhaustBudget() {
  if (state.exhausted) return;
  state.exhausted = true;
  state.spentUsd = round(effectiveCap() + OVERSHOOT_USD);
}

const isAmount = (value: unknown): value is number =>
  typeof value === "number" && Number.isFinite(value) && value > 0 && value <= MAX_USD;

export function getBudget(_req: IncomingMessage, res: ServerResponse) {
  sendData(res, statusOf());
}

export async function putBudget(req: IncomingMessage, res: ServerResponse) {
  const body = await readJson<Partial<BudgetLimits>>(req);
  const bad = (
    [
      ["dailyUsd", body?.dailyUsd],
      ["runUsd", body?.runUsd],
    ] as const
  )
    .filter(([, value]) => !isAmount(value))
    .map(([field]) => ({ field, code: "INVALID" }));
  if (bad.length > 0) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, bad);
    return;
  }
  state.dailyUsd = round(body?.dailyUsd as number);
  state.runUsd = round(body?.runUsd as number);
  sendData(res, statusOf());
}

/** Core's rule: a raise must beat the cap in force, else `VALIDATION_FAILED` on `dailyUsd`. */
export async function raiseToday(req: IncomingMessage, res: ServerResponse) {
  const body = await readJson<Partial<BudgetRaise>>(req);
  const dailyUsd = body?.dailyUsd;
  if (!isAmount(dailyUsd) || round(dailyUsd) <= effectiveCap()) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "dailyUsd", code: "INVALID" }]);
    return;
  }
  state.overrideUsd = round(dailyUsd);
  sendData(res, statusOf());
}

/** An org's own caps (M6 6.2-5): null is "no org cap". Spend is the org's own, never the platform total. */
type OrgState = { dailyUsd: number | null; runUsd: number | null; overrideUsd: number | null };
const ORG_SPENT_USD = 0.4321;
const orgStates = new Map<string, OrgState>();
const orgState = (orgId: string): OrgState => {
  const found = orgStates.get(orgId) ?? { dailyUsd: null, runUsd: null, overrideUsd: null };
  orgStates.set(orgId, found);
  return found;
};

function orgStatusOf(orgId: string): OrgBudgetStatus {
  const org = orgState(orgId);
  const raised = org.overrideUsd !== null && org.dailyUsd !== null && org.overrideUsd > org.dailyUsd;
  return {
    dailyUsd: org.dailyUsd,
    runUsd: org.runUsd,
    todayOverrideUsd: org.overrideUsd,
    effectiveDailyUsd: org.dailyUsd === null ? null : raised ? org.overrideUsd : org.dailyUsd,
    spentTodayUsd: ORG_SPENT_USD,
    unpricedCallsToday: 0,
    resetsAt: resetsAt(),
  };
}

export function getOrgBudget(_req: IncomingMessage, res: ServerResponse, orgId: string) {
  sendData(res, orgStatusOf(orgId));
}

const orgCapProblem = (field: string, value: number | null | undefined) => {
  if (value === undefined) return [{ field, code: "REQUIRED" }];
  return value === null || isAmount(value) ? [] : [{ field, code: "INVALID" }];
};

/** Core's rule: both keys are required; null clears, a number must satisfy `0 < cap <= 1000`. */
export async function putOrgBudget(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<Partial<OrgBudgetLimits>>(req);
  const bad = (["dailyUsd", "runUsd"] as const).flatMap((field) => orgCapProblem(field, body?.[field]));
  if (bad.length > 0) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, bad);
    return;
  }
  const org = orgState(orgId);
  org.dailyUsd = body?.dailyUsd == null ? null : round(body.dailyUsd);
  org.runUsd = body?.runUsd == null ? null : round(body.runUsd);
  sendData(res, orgStatusOf(orgId));
}

export async function raiseOrgToday(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<Partial<BudgetRaise>>(req);
  const org = orgState(orgId);
  const dailyUsd = body?.dailyUsd;
  const inForce = Math.max(org.dailyUsd ?? 0, org.overrideUsd ?? 0);
  if (org.dailyUsd === null || !isAmount(dailyUsd) || round(dailyUsd) <= inForce) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "dailyUsd", code: "INVALID" }]);
    return;
  }
  org.overrideUsd = round(dailyUsd);
  sendData(res, orgStatusOf(orgId));
}
