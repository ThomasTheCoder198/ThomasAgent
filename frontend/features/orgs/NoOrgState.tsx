import { getTranslations } from "next-intl/server";

import { EmptyState } from "@/features/shell/EmptyState";

import { CreateOrgButton } from "./CreateOrgButton";

/** Business pages need an org (R1); before the first one exists the operator can create it from here. */
export async function NoOrgState() {
  const t = await getTranslations("orgs");
  return (
    <div className="flex h-full flex-col items-center justify-center p-6">
      <EmptyState level="h1" line="model" title={t("noOrgTitle")} body={t("noOrgBody")}>
        <CreateOrgButton className="mt-3" label={t("new")} />
      </EmptyState>
    </div>
  );
}
