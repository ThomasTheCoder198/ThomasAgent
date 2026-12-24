import { validateOptionalUsd } from "@/features/budget/usd-input";
import type { FieldError } from "@/lib/api/field-errors";
import type { McpKey, McpKeyInput, McpKeyPatch } from "@/lib/core/types";
import { runeLength } from "@/lib/validation";

import { DAY_MS, MCP_KEY_NAME_MAX_RUNES, MCP_RATE_MAX, MCP_RATE_MIN, type MCP_EXPIRY_DAYS } from "./contract";

export type ExpiryChoice = "never" | `${(typeof MCP_EXPIRY_DAYS)[number]}` | "date";

/** The create/edit form as typed: numbers stay strings so an empty box means "default" or "no cap". */
export type KeyDraft = {
  name: string;
  rate: string;
  cap: string;
  expiry: ExpiryChoice;
  /** `YYYY-MM-DD` in the operator's time zone; read only when `expiry` is `date`. */
  date: string;
};

type KeyField = "name" | "rate" | "cap" | "expiresAt";
export type KeyProblem =
  "required" | "tooLong" | "range" | "invalid" | "tooSmall" | "past" | "taken" | "serverRejected";
export type FieldErrors = Partial<Record<KeyField, KeyProblem>>;

const INTEGER = /^\d+$/;
const DATE = /^\d{4}-\d{2}-\d{2}$/;
const DATE_PAD = 2;

export const emptyDraft: KeyDraft = { name: "", rate: "", cap: "", expiry: "never", date: "" };

const pad = (n: number) => String(n).padStart(DATE_PAD, "0");
/** `YYYY-MM-DD` of an instant in the operator's time zone, the value a date input holds. */
const dateKeyOf = (iso: string) => {
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

export function draftOfKey(key: McpKey): KeyDraft {
  return {
    name: key.name,
    rate: key.ratePerMinute === null ? "" : String(key.ratePerMinute),
    cap: key.dailyCapUsd === null ? "" : String(key.dailyCapUsd),
    expiry: key.expiresAt ? "date" : "never",
    date: key.expiresAt ? dateKeyOf(key.expiresAt) : "",
  };
}

/** A chosen day expires at its last second, so "today" is not already past. */
function endOfDay(date: string): Date | null {
  if (!DATE.test(date)) return null;
  const at = new Date(`${date}T23:59:59`);
  return Number.isNaN(at.getTime()) ? null : at;
}

function expiryOf(draft: KeyDraft, now: Date): Date | null {
  if (draft.expiry === "never") return null;
  if (draft.expiry === "date") return endOfDay(draft.date);
  return new Date(now.getTime() + Number(draft.expiry) * DAY_MS);
}

type Parsed = { ok: true; value: number | null } | { ok: false; problem: KeyProblem };

function parseRate(raw: string): Parsed {
  const text = raw.trim();
  if (text === "") return { ok: true, value: null };
  if (!INTEGER.test(text)) return { ok: false, problem: "invalid" };
  const value = Number(text);
  return value >= MCP_RATE_MIN && value <= MCP_RATE_MAX
    ? { ok: true, value }
    : { ok: false, problem: "range" };
}

function parseCap(raw: string): Parsed {
  const result = validateOptionalUsd(raw, { min: 0 });
  if (!result.ok) return { ok: false, problem: result.problem === "tooSmall" ? "tooSmall" : "invalid" };
  // Core wants a cap above zero; empty is how "no cap" is said.
  return result.value !== null && result.value <= 0
    ? { ok: false, problem: "tooSmall" }
    : { ok: true, value: result.value };
}

function nameProblem(name: string): KeyProblem | undefined {
  const length = runeLength(name.trim());
  if (length === 0) return "required";
  return length > MCP_KEY_NAME_MAX_RUNES ? "tooLong" : undefined;
}

function expiryProblem(draft: KeyDraft, now: Date, keep?: string | null): KeyProblem | undefined {
  if (draft.expiry !== "date") return undefined;
  const at = endOfDay(draft.date);
  if (!at) return "invalid";
  const untouched = Boolean(keep) && draft.date === dateKeyOf(keep as string);
  return at.getTime() <= now.getTime() && !untouched ? "past" : undefined;
}

/**
 * Mirrors core's bounds: name 1..80 runes trimmed, rate an integer 1..600 (empty = platform default), cap above zero
 * (empty = none), expiry in the future. `keep` is an existing key's expiry, which stays allowed while untouched.
 */
export function validateKeyDraft(draft: KeyDraft, now: Date = new Date(), keep?: string | null): FieldErrors {
  const rate = parseRate(draft.rate);
  const cap = parseCap(draft.cap);
  const found: FieldErrors = {
    name: nameProblem(draft.name),
    rate: rate.ok ? undefined : rate.problem,
    cap: cap.ok ? undefined : cap.problem,
    expiresAt: expiryProblem(draft, now, keep),
  };
  return Object.fromEntries(Object.entries(found).filter(([, problem]) => problem)) as FieldErrors;
}

export const hasErrors = (errors: FieldErrors) => Object.keys(errors).length > 0;

/** The create body. Call only after `validateKeyDraft` returned no errors. */
export function toInput(draft: KeyDraft, now: Date = new Date()): McpKeyInput {
  const rate = parseRate(draft.rate);
  const cap = parseCap(draft.cap);
  return {
    name: draft.name.trim(),
    ratePerMinute: rate.ok ? rate.value : null,
    dailyCapUsd: cap.ok ? cap.value : null,
    expiresAt: expiryOf(draft, now)?.toISOString() ?? null,
  };
}

/** Whether the draft's expiry says what the key already has, so it need not be sent. */
function expiryUnchanged(draft: KeyDraft, key: McpKey): boolean {
  if (draft.expiry === "never") return key.expiresAt === null;
  return draft.expiry === "date" && key.expiresAt !== null && draft.date === dateKeyOf(key.expiresAt);
}

/** The PATCH body: only what the operator changed, so an untouched (maybe past) expiry is never re-sent. */
export function toPatch(draft: KeyDraft, key: McpKey, now: Date = new Date()): McpKeyPatch {
  const next = toInput(draft, now);
  const changes: McpKeyPatch = {
    name: next.name === key.name ? undefined : next.name,
    ratePerMinute: next.ratePerMinute === key.ratePerMinute ? undefined : next.ratePerMinute,
    dailyCapUsd: next.dailyCapUsd === key.dailyCapUsd ? undefined : next.dailyCapUsd,
    expiresAt: expiryUnchanged(draft, key) ? undefined : (next.expiresAt ?? null),
  };
  // `undefined` means "leave as is" and must not reach the body; `null` means "clear".
  return Object.fromEntries(
    Object.entries(changes).filter(([, value]) => value !== undefined),
  ) as McpKeyPatch;
}

/** The server's own field names, mapped onto the form's. */
const SERVER_FIELDS: Record<string, KeyField> = {
  name: "name",
  ratePerMinute: "rate",
  dailyCapUsd: "cap",
  expiresAt: "expiresAt",
};

/** Field errors core attached to a refusal, shown under the field it names. */
export function serverFieldErrors(fields: FieldError[]): FieldErrors {
  const errors: FieldErrors = {};
  for (const { field } of fields) {
    const known = SERVER_FIELDS[field];
    if (known) errors[known] = "serverRejected";
  }
  return errors;
}

/** Name Claude Code shows for the server: the Agent's name lower-cased, accents stripped, other characters → `-`. */
export function slugOf(name: string, fallback: string): string {
  const slug = name
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .replace(/đ/gi, "d")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug || fallback;
}

export const KEY_PLACEHOLDER = "<key>";

/** `claude mcp add …` for an Agent; without a secret the key is the `<key>` placeholder. */
export function claudeCommand(slug: string, endpointUrl: string, secret?: string): string {
  return `claude mcp add --transport http ${slug} ${endpointUrl} --header "Authorization: Bearer ${secret ?? KEY_PLACEHOLDER}"`;
}
