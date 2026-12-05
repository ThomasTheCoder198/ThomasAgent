import {
  PERMISSION_CODES,
  PERMISSION_GROUPS,
  PRESETS,
  type PermissionAction,
  type PermissionCode,
  type PermissionGroup,
  type PermissionPreset,
} from "@/lib/permissions/catalog.gen";
import { normalize } from "@/lib/permissions/set";

/** The codes a person ticked themselves. What the matrix shows is `shown(chosen)`: ticks plus what they imply. */
export type Chosen = ReadonlySet<PermissionCode>;
/** The permission set of the signed-in actor; null for the platform admin, who may tick anything (spec 5.4). */
export type Held = ReadonlySet<string> | null;

const KNOWN: ReadonlySet<string> = new Set(PERMISSION_CODES);

/** The code of a matrix cell, or null when the group has no such action (the cell shows a dash). */
export function cellCode(group: PermissionGroup, action: PermissionAction): PermissionCode | null {
  const code = `${group.key}.${action}`;
  return group.actions.includes(action) && KNOWN.has(code) ? (code as PermissionCode) : null;
}

/** Every tick plus what core would add (a group's read, the explicit requires). Same closure as core's Normalize. */
export const shown = (chosen: Chosen): ReadonlySet<PermissionCode> => new Set(normalize([...chosen]));

/** What the request carries: the normalized, sorted set core would store. */
export const toPermissions = (chosen: Chosen): PermissionCode[] => normalize([...chosen]);

/** The tick that keeps `code` on, or null when `code` stands on its own and can be unticked. */
export function requiredBy(code: PermissionCode, chosen: Chosen): PermissionCode | null {
  for (const other of chosen) {
    if (other !== code && normalize([other]).includes(code)) return other;
  }
  return null;
}

/** Why a cell cannot be changed: `held` is the actor lacking the code (5.4), `required` another tick needs it. */
export type Lock = { kind: "notHeld" } | { kind: "required"; by: PermissionCode };

export const isHeld = (code: PermissionCode, held: Held): boolean => held === null || held.has(code);

export function lockOf(code: PermissionCode, chosen: Chosen, held: Held): Lock | null {
  if (!isHeld(code, held)) return { kind: "notHeld" };
  const by = shown(chosen).has(code) ? requiredBy(code, chosen) : null;
  return by ? { kind: "required", by } : null;
}

/** Ticks or unticks one cell; a locked cell is left alone, so the set never reaches a state core would refuse. */
export function toggle(chosen: Chosen, code: PermissionCode, on: boolean, held: Held): Chosen {
  if (lockOf(code, chosen, held)) return chosen;
  const next = new Set(chosen);
  if (on) next.add(code);
  else next.delete(code);
  return next;
}

/** A preset fills exactly its codes (every preset is already closed under normalize). */
export const presetSet = (preset: PermissionPreset): Chosen => new Set(normalize(preset.permissions));

/** A delegated actor can use a preset only when all of it is theirs: otherwise core would answer FORBIDDEN. */
export const presetAllowed = (preset: PermissionPreset, held: Held): boolean =>
  normalize(preset.permissions).every((code) => isHeld(code, held));

export function presetFor(codes: readonly string[]): PermissionPreset | null {
  const set = new Set(codes);
  return (
    PRESETS.find((preset) => {
      const own = normalize(preset.permissions);
      return own.length === set.size && own.every((code) => set.has(code));
    }) ?? null
  );
}

/** Whether `held` holds every code of `codes`: the delegation test of spec 5.4 (a set that is not a subset is stronger). */
export const isWithin = (codes: readonly string[], held: Held): boolean =>
  held === null || codes.every((code) => held.has(code));

export const GROUPS = PERMISSION_GROUPS;
