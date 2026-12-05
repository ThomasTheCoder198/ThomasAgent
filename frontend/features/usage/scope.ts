import type { Access } from "@/lib/permissions/access";

type Org = { id: string; name: string };

/**
 * Which org the numbers are for. The admin may pick any org (or all of them); a member only ever sees the org
 * they are working in, whatever `?orgId=` says, so the page never asks core for a platform-wide view or for an
 * org they do not belong to.
 */
export function usageScopeFor(
  access: Access,
  current: Org | null,
  requestedOrgId: string | undefined,
): { kind: "locked"; selected: Org | null } | { kind: "free"; requestedOrgId: string | undefined } {
  if (!access.isPlatformAdmin) return { kind: "locked", selected: current };
  return { kind: "free", requestedOrgId };
}
