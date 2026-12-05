import "server-only";

import { notFound } from "next/navigation";

import { getMe } from "@/features/auth/session";
import type { Me } from "@/features/auth/types";

import { accessFor, canAccess, type Access } from "./access";
import type { PermissionCode } from "./catalog.gen";

/** For server components and loaders: the same answer `useCan` gives in the browser for the org `orgId`. */
export function canServer(
  me: Pick<Me, "kind" | "memberships">,
  orgId: string | null | undefined,
  code: PermissionCode,
): boolean {
  return canAccess(accessFor(me, orgId), code);
}

/** The caller's access in `orgId` (one /auth/me per request). */
export async function getAccess(orgId: string | null | undefined): Promise<Access> {
  return accessFor(await getMe(), orgId);
}

/** A page the member cannot read is the 404 state, the same answer core gives for what they may not see. */
export async function requireCan(orgId: string, code: PermissionCode): Promise<Access> {
  const access = await getAccess(orgId);
  if (!canAccess(access, code)) notFound();
  return access;
}
