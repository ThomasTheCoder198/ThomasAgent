import "server-only";

import type { Me } from "@/features/auth/types";

import { accessFor, canAccess } from "./access";
import type { PermissionCode } from "./catalog.gen";

/** For server components and loaders: the same answer `useCan` gives in the browser for the org `orgId`. */
export function canServer(
  me: Pick<Me, "kind" | "memberships">,
  orgId: string | null | undefined,
  code: PermissionCode,
): boolean {
  return canAccess(accessFor(me, orgId), code);
}
