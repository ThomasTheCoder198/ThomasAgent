import { getTranslations } from "next-intl/server";

import { UsageSkeleton } from "@/features/usage/UsageSkeleton";

export default async function UsageLoading() {
  const t = await getTranslations("common");
  return (
    <div role="status" aria-busy className="h-full overflow-y-auto">
      <span className="sr-only">{t("loading")}</span>
      <UsageSkeleton />
    </div>
  );
}
