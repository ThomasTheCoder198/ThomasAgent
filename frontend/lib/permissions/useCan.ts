"use client";

import { useContext } from "react";

import { canAccess, type Access } from "./access";
import type { PermissionCode } from "./catalog.gen";
import { PermissionsContext } from "./PermissionsProvider";

/** UI only: hides what the server would refuse anyway. */
export function useCan(code: PermissionCode): boolean {
  return canAccess(useContext(PermissionsContext), code);
}

export function useIsPlatformAdmin(): boolean {
  return useContext(PermissionsContext).isPlatformAdmin;
}

/** The whole access object, for helpers that decide over several codes at once (nav, tabs). */
export function useAccess(): Access {
  return useContext(PermissionsContext);
}
