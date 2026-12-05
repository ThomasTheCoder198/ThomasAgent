import type { ReactNode } from "react";

import { PermissionsProvider } from "./PermissionsProvider";
import { normalize } from "./set";
import { PRESETS } from "./catalog.gen";

type PresetKey = (typeof PRESETS)[number]["key"];

/** The normalized set of a preset, as core stores it. */
export const presetSet = (key: PresetKey): string[] =>
  normalize(PRESETS.find((p) => p.key === key)?.permissions ?? []);

/** Renders children as a member who holds exactly `codes` (normalized like core does). */
export function AsMember({ codes, children }: { codes: readonly string[]; children: ReactNode }) {
  return (
    <PermissionsProvider isPlatformAdmin={false} permissions={normalize(codes)}>
      {children}
    </PermissionsProvider>
  );
}

export function AsAdmin({ children }: { children: ReactNode }) {
  return (
    <PermissionsProvider isPlatformAdmin permissions={[]}>
      {children}
    </PermissionsProvider>
  );
}
