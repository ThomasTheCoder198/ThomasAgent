import { MembersSection } from "@/features/members/MembersSection";

/**
 * The Members tab body (RBAC C4). `selfEmail` is the signed-in member's email (null for the platform admin, who has
 * no member row). Members save at once, so nothing here belongs to the models tab's Save bar draft.
 */
export function MembersSlot({ orgId, selfEmail }: { orgId: string; selfEmail: string | null }) {
  return (
    <div className="mx-auto w-full max-w-5xl px-4 pt-2 pb-16 md:px-6 lg:px-8">
      <MembersSection orgId={orgId} selfEmail={selfEmail} />
    </div>
  );
}
