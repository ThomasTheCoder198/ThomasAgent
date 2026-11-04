import type { IncomingMessage, ServerResponse } from "node:http";

import type { UsageSummary } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { sendPage, sendFieldError } from "./http.ts";
import { findOrg } from "./orgs.ts";

const MS_PER_DAY = 86_400_000;
const DEFAULT_RANGE_DAYS = 30;
/** Core's `CORE_USAGE_MAX_RANGE_DAYS`. */
const MAX_RANGE_DAYS = 92;
const SCALE = 1_000_000;
/** What the demo org's share of the platform's spend is; another org with no calls reads all zeros, like core. */
const ORG_SHARE = 0.6;
/** Every seeded day costs between these, except the quiet ones and today (pinned so Settings and /usage agree). */
const DAY_COST_BASE = 0.2;
const DAY_COST_SPAN = 1.6;
const QUIET_EVERY = 6;
const HASH_MOD = 100;
const CALLS_PER_USD = 9;
const INPUT_TOKENS_PER_CALL = 1_150;
const OUTPUT_TOKENS_PER_CALL = 260;
/** Today's platform spend (all orgs): the Budget guard row reports the same figure. */
export const TODAY_COST_USD = 1.2345;
/** Calls with no provider cost and no price row: the summary counts them, every row coalesces them to 0 (R3). */
const UNPRICED_CALLS = 3;
const MODELS = [
  { provider: "openrouter", modelRef: "anthropic/claude-sonnet-5.5", share: 0.72, p95: 3_150 },
  { provider: "openrouter", modelRef: "typesafe/jev-1.14", share: 0.28, p95: 640 },
] as const;
const UNPRICED_MODEL = { provider: "local", modelRef: "qwen3-14b-instruct", p95: 1_900 } as const;
const ROLES = [
  { role: "chat.default", share: 0.7 },
  { role: "decision", share: 0.18 },
  { role: "chat.fast", share: 0.12 },
] as const;
const TOOLS = [
  { tool: "kb_search", calls: 64, errors: 4 },
  { tool: "kb_read_section", calls: 31, errors: 1 },
  { tool: "linear_create_issue", calls: 6, errors: 2 },
] as const;
const ISO_DATE_LENGTH = 10;
const MODEL_ERROR_RATE = 0.03;

const round = (usd: number) => Math.round(usd * SCALE) / SCALE;
const dayStart = (ms: number) => ms - (ms % MS_PER_DAY);
const dateOf = (ms: number) => new Date(ms).toISOString().slice(0, ISO_DATE_LENGTH);

const HASH_MULTIPLIER = 31;
const HASH_MODULUS = 9_973;

/** A stable pseudo-random number per calendar day, so a reload never redraws the chart. */
function hashOf(date: string): number {
  let hash = 0;
  for (const char of date) hash = (hash * HASH_MULTIPLIER + char.charCodeAt(0)) % HASH_MODULUS;
  return hash;
}

function platformDayCost(dayMs: number, todayMs: number): number {
  if (dayMs > todayMs) return 0;
  if (dayMs === todayMs) return TODAY_COST_USD;
  const hash = hashOf(dateOf(dayMs));
  if (hash % QUIET_EVERY === 0) return 0;
  return round(DAY_COST_BASE + ((hash % HASH_MOD) / HASH_MOD) * DAY_COST_SPAN);
}

/** The days of `[fromMs, toMs)` that cost something, scaled by `share` (1 for the whole platform). */
function dailyRows(fromMs: number, toMs: number, share: number, todayMs: number): UsageSummary["byDay"] {
  const rows: UsageSummary["byDay"] = [];
  for (let day = dayStart(fromMs); day < toMs; day += MS_PER_DAY) {
    const costUsd = round(platformDayCost(day, todayMs) * share);
    if (costUsd === 0) continue;
    const calls = Math.max(1, Math.round(costUsd * CALLS_PER_USD));
    rows.push({
      day: new Date(day).toISOString(),
      costUsd,
      calls,
      inputTokens: calls * INPUT_TOKENS_PER_CALL,
      outputTokens: calls * OUTPUT_TOKENS_PER_CALL,
    });
  }
  return rows;
}

/** Cost by model, role and tool for a total and call count; the unpriced model shows 0 beside its calls (R3). */
function breakdowns(total: number, calls: number, unpriced: number) {
  const priced = Math.max(calls - unpriced, 0);
  const byModel: UsageSummary["byModel"] = [
    ...MODELS.map((m) => ({
      provider: m.provider,
      modelRef: m.modelRef,
      costUsd: round(total * m.share),
      calls: Math.round(priced * m.share),
      errorCalls: Math.round(priced * m.share * MODEL_ERROR_RATE),
      p95DurationMs: m.p95,
    })),
    { ...UNPRICED_MODEL, costUsd: 0, calls: unpriced, errorCalls: 0, p95DurationMs: UNPRICED_MODEL.p95 },
  ];
  const byRole = ROLES.map((r) => ({
    role: r.role,
    costUsd: round(total * r.share),
    calls: Math.round(calls * r.share),
  }));
  return { byModel, byRole, toolErrorRate: TOOLS.map((t) => ({ ...t })) };
}

function summaryOf(fromMs: number, toMs: number, share: number, now: number): UsageSummary {
  const byDay = dailyRows(fromMs, toMs, share, dayStart(now));
  const total = round(byDay.reduce((sum, d) => sum + d.costUsd, 0));
  const calls = byDay.reduce((sum, d) => sum + d.calls, 0);
  const unpriced = total > 0 ? UNPRICED_CALLS : 0;
  const empty = { byModel: [], byRole: [], toolErrorRate: [] };
  return {
    from: new Date(fromMs).toISOString(),
    to: new Date(toMs).toISOString(),
    totalCostUsd: total,
    unpricedCalls: unpriced,
    byDay,
    ...(total === 0 ? empty : breakdowns(total, calls, unpriced)),
  };
}

type Range = { fromMs: number; toMs: number };

/** Core's rules: both bounds or neither, RFC 3339, from before to, at most 92 days. */
function parseRange(params: URLSearchParams, now: number): Range | { field: string; code: string } {
  const from = params.get("from");
  const to = params.get("to");
  if (!from && !to) {
    const toMs = dayStart(now) + MS_PER_DAY;
    return { fromMs: toMs - DEFAULT_RANGE_DAYS * MS_PER_DAY, toMs };
  }
  if (!from || !to) return { field: from ? "to" : "from", code: "REQUIRED" };
  const fromMs = Date.parse(from);
  const toMs = Date.parse(to);
  if (Number.isNaN(fromMs)) return { field: "from", code: "INVALID" };
  if (Number.isNaN(toMs) || toMs <= fromMs) return { field: "to", code: "INVALID" };
  if (toMs - fromMs > MAX_RANGE_DAYS * MS_PER_DAY) return { field: "to", code: "TOO_WIDE" };
  return { fromMs, toMs };
}

/** `GET /api/v1/usage?from=&to=&orgId=`: synthetic, deterministic cost by day, model and role. */
export function getUsage(req: IncomingMessage, res: ServerResponse, group?: string) {
  const params = new URL(req.url ?? "/", "http://mock-core").searchParams;
  const range = parseRange(params, Date.now());
  if ("field" in range) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [range]);
    return;
  }
  const orgId = params.get("orgId");
  const share = !orgId ? 1 : findOrg(orgId) ? ORG_SHARE : 0;
  const summary = summaryOf(range.fromMs, range.toMs, share, Date.now());
  if (group === "days") return sendPage(req, res, summary.byDay);
  if (group === "models") return sendPage(req, res, summary.byModel);
  if (group === "roles") return sendPage(req, res, summary.byRole);
  if (group === "tools") return sendPage(req, res, summary.toolErrorRate);
  // Core pages every breakdown in the same response; the mock steps them by one shared offset.
  const longest = Math.max(
    summary.byDay.length,
    summary.byModel.length,
    summary.byRole.length,
    summary.toolErrorRate.length,
  );
  const offsets = Array.from({ length: longest }, (_, index) => index);
  sendPage(req, res, offsets, {
    mapData: (page) => {
      const start = page[0] ?? 0;
      const end = (page.at(-1) ?? -1) + 1;
      const slice = <T>(rows: readonly T[]) => rows.slice(start, end);
      return {
        from: summary.from,
        to: summary.to,
        totalCostUsd: summary.totalCostUsd,
        unpricedCalls: summary.unpricedCalls,
        byDay: slice(summary.byDay),
        byModel: slice(summary.byModel),
        byRole: slice(summary.byRole),
        toolErrorRate: slice(summary.toolErrorRate),
      };
    },
  });
}
