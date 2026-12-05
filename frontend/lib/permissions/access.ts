import type { Me } from "@/features/auth/types";

import type { PermissionCode } from "./catalog.gen";
import { can } from "./set";

export const PLATFORM_ADMIN_KIND = "platform_admin";

export type Access = {
  /** The platform admin holds every permission in every org, so no set is listed for them. */
  isPlatformAdmin: boolean;
  permissions: readonly string[];
};

/** A member's set is the membership of the org in view, otherwise empty (never another org's set). */
export function accessFor(me: Pick<Me, "kind" | "memberships">, orgId: string | null | undefined): Access {
  if (me.kind === PLATFORM_ADMIN_KIND) return { isPlatformAdmin: true, permissions: [] };
  const membership = orgId ? me.memberships.find((m) => m.orgId === orgId) : undefined;
  return { isPlatformAdmin: false, permissions: membership?.permissions ?? [] };
}

export function canAccess(access: Access, code: PermissionCode): boolean {
  return access.isPlatformAdmin || can(access.permissions, code);
}

/** What a platform admin holds; loaders that serve platform data are told this explicitly. */
export const ADMIN_ACCESS: Access = { isPlatformAdmin: true, permissions: [] };

/** A member (not the platform admin) sees no platform data: models, providers, roles, budget, jobs. */
export const isMemberAccess = (access: Access): boolean => !access.isPlatformAdmin;
