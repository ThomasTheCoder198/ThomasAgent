import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";

import { MEMBER_PATHS, type Member, type MemberInvite, type MemberPermissionsUpdate } from "./contract";
import type { MemberResend } from "./contract";

/** One page of members; `q` matches the email or the display name. */
export const listMembersPage =
  (orgId: string, locale: Locale): FetchPage<Member> =>
  async (cursor, limit, q, signal) => {
    const { data, page } = await apiFetchPage<Member[]>(
      `${MEMBER_PATHS.members(orgId)}?${pageQuery(limit, cursor, q)}`,
      { locale, signal },
    );
    return { data, page };
  };

/** `locale` is the language of the invitation email: the inviter's UI language (spec 7.3). */
export const inviteMember = (orgId: string, email: string, permissions: string[], locale: Locale) => {
  const body: MemberInvite = { email, permissions, locale };
  return apiFetch<Member>(MEMBER_PATHS.members(orgId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
};

export const updateMemberPermissions = (orgId: string, id: string, permissions: string[], locale: Locale) => {
  const body: MemberPermissionsUpdate = { permissions };
  return apiFetch<Member>(MEMBER_PATHS.member(orgId, id), {
    method: "PATCH",
    body: JSON.stringify(body),
    locale,
  });
};

/** Removes a member or cancels an invitation. */
export const removeMember = (orgId: string, id: string, locale: Locale) =>
  apiFetch<undefined>(MEMBER_PATHS.member(orgId, id), { method: "DELETE", locale });

/** Renews the expiry and queues the email again; the answer's `emailStatus` says whether it was queued. */
export const resendInvite = (orgId: string, id: string, locale: Locale) => {
  const body: MemberResend = { locale };
  return apiFetch<Member>(MEMBER_PATHS.resend(orgId, id), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
};
