import { canAccess, type Access } from "./access";
import type { PermissionCode } from "./catalog.gen";

export type NavKey = "agents" | "knowledgeBases" | "tools" | "usage" | "settings";

/** Each nav item opens only for the permission that reads what the page lists (spec §8). */
const NAV_READ: Record<Exclude<NavKey, "settings">, PermissionCode> = {
  agents: "agents.read",
  knowledgeBases: "knowledge_bases.read",
  tools: "tools.read",
  usage: "usage.read",
};

/** Settings holds the platform tab (admin) and the Members section (`members.read`). */
const SETTINGS_MEMBER_CODE: PermissionCode = "members.read";

export function canSeeNav(access: Access, key: NavKey): boolean {
  if (key === "settings") return access.isPlatformAdmin || canAccess(access, SETTINGS_MEMBER_CODE);
  return canAccess(access, NAV_READ[key]);
}
