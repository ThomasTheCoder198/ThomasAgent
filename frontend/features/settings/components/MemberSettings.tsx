import { getTranslations } from "next-intl/server";

import { PageHeader } from "@/features/shell/PageHeader";

import { MembersSlot } from "./MembersSlot";

/**
 * Settings for a member: only the org tab, which holds the Members section. The platform tab, providers, roles,
 * budget and jobs are the admin's, so none of them is rendered or loaded.
 */
export async function MemberSettings({ orgId, selfEmail }: { orgId: string; selfEmail: string }) {
  const t = await getTranslations("settings");
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} />
      <div className="mx-auto w-full max-w-5xl px-4 pt-6 pb-16 md:px-6 lg:px-8">
        <MembersSlot orgId={orgId} selfEmail={selfEmail} />
      </div>
    </div>
  );
}
