import { ADMIN_ACCESS } from "./access";

/**
 * Stand-in for `./useCan` in tests that exercise a control as the platform admin, without a provider:
 * `vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"))`.
 */
export const useCan = () => true;
export const useIsPlatformAdmin = () => true;
export const useAccess = () => ADMIN_ACCESS;
