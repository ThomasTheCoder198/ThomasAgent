import { renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { accessFor } from "./access";
import { PermissionsProvider } from "./PermissionsProvider";
import { useCan, useIsPlatformAdmin } from "./useCan";

const ORG_A = "org-a";
const ORG_B = "org-b";
const member = {
  kind: "member" as const,
  memberships: [{ orgId: ORG_A, permissions: ["agents.read", "chat.use"] }],
};
const admin = { kind: "platform_admin" as const, memberships: [] };

function wrapperFor(me: typeof member | typeof admin, orgId: string) {
  const access = accessFor(me, orgId);
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <PermissionsProvider isPlatformAdmin={access.isPlatformAdmin} permissions={access.permissions}>
        {children}
      </PermissionsProvider>
    );
  };
}

describe("useCan", () => {
  it("lets the platform admin do everything, in any org", () => {
    const { result } = renderHook(() => [useCan("members.delete"), useIsPlatformAdmin()], {
      wrapper: wrapperFor(admin, ORG_B),
    });
    expect(result.current).toEqual([true, true]);
  });

  it("gives a member exactly the codes of the current org", () => {
    const { result } = renderHook(
      () => [useCan("agents.read"), useCan("agents.create"), useIsPlatformAdmin()],
      {
        wrapper: wrapperFor(member, ORG_A),
      },
    );
    expect(result.current).toEqual([true, false, false]);
  });

  it("gives a member of another org nothing", () => {
    const { result } = renderHook(() => useCan("agents.read"), { wrapper: wrapperFor(member, ORG_B) });
    expect(result.current).toBe(false);
  });

  it("denies everything without a provider", () => {
    const { result } = renderHook(() => [useCan("chat.use"), useIsPlatformAdmin()]);
    expect(result.current).toEqual([false, false]);
  });
});
