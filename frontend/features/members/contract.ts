import type { Member, MemberInvite, MemberPermissionsUpdate, MemberResend } from "@/lib/core/types";
import { LOGIN_ROUTE } from "@/features/auth/paths";

/** Core's members API (contracts/openapi/core.v1.yaml, tag Members), org-scoped. */
const enc = encodeURIComponent;
const base = (orgId: string) => `/api/v1/orgs/${enc(orgId)}/members`;

export const MEMBER_PATHS = {
  members: base,
  member: (orgId: string, id: string) => `${base(orgId)}/${enc(id)}`,
  resend: (orgId: string, id: string) => `${base(orgId)}/${enc(id)}/resend`,
} as const;

export type { Member, MemberInvite, MemberPermissionsUpdate, MemberResend };

export type MemberStatus = Member["status"];
export type EmailStatus = Member["emailStatus"];

/** Core normalizes emails to lower case and trims them; the session email is compared the same way. */
export const normalizeEmail = (email: string): string => email.trim().toLowerCase();

/** Same shape check as the mock and the form; core stays the authority (`VALIDATION_FAILED` on `email`). */
export const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/**
 * The login page the invitation email links to. Core's API exposes no URL, so it is built from the web origin that
 * serves this page, which is what `CORE_PUBLIC_WEB_URL` is for the same deployment.
 */
export const loginLink = (origin: string): string => `${origin}${LOGIN_ROUTE}`;
