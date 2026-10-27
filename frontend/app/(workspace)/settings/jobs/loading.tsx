import { getTranslations } from "next-intl/server";

import { JobsSkeleton } from "@/features/jobs/JobsSkeleton";

export default async function JobsLoading() {
  const t = await getTranslations("common");
  return (
    <div role="status" aria-busy className="h-full overflow-y-auto">
      <span className="sr-only">{t("loading")}</span>
      <JobsSkeleton />
    </div>
  );
}
