"use client";

import { createContext, useMemo, type ReactNode } from "react";

import type { Access } from "./access";

/** Outside a provider nobody can do anything: a missing provider must never grant access. */
export const NO_ACCESS: Access = { isPlatformAdmin: false, permissions: [] };

export const PermissionsContext = createContext<Access>(NO_ACCESS);

export function PermissionsProvider({
  isPlatformAdmin,
  permissions,
  children,
}: Access & { children: ReactNode }) {
  const value = useMemo(() => ({ isPlatformAdmin, permissions }), [isPlatformAdmin, permissions]);
  return <PermissionsContext.Provider value={value}>{children}</PermissionsContext.Provider>;
}
