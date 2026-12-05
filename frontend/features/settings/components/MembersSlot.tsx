import { MembersSection } from "@/features/members/MembersSection";

/**
 * Where the Members section (RBAC C4) mounts: the whole page for a member, and the end of the org tab for the admin.
 * `selfEmail` is the signed-in member's email (null for the platform admin, who has no member row).
 */
export function MembersSlot({ orgId, selfEmail }: { orgId: string; selfEmail: string | null }) {
  return <MembersSection orgId={orgId} selfEmail={selfEmail} />;
}
