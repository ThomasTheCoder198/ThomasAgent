import type { Membership, UserKind } from "@/lib/core/types";

/** Mirrors `User` in contracts/openapi/core.v1.yaml. */
export type SessionUser = { id: string; email: string; displayName: string };

/** `GET /auth/me`: who is signed in, what kind, and (for a member) the permissions held in each org. */
export type Me = { user: SessionUser; kind: UserKind; memberships: Membership[] };

/** `GET /auth/providers` (public): the optional sign-in methods this core has configured. */
export type AuthProviders = { google: boolean };
