import { useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";

/** The Settings row's title, hint, link and listed count while core's Jobs read is pending. */
export function JobsLinkSkeleton() {
  const t = useTranslations("jobs.settings");
  return (
    <div role="status" aria-busy className="border-divider border-b py-6">
      <span className="sr-only">{t("loading")}</span>
      <div aria-hidden>
        <Skeleton className="h-5 w-32" />
        <Skeleton className="mt-2 h-4 w-64 max-w-full" />
        <Skeleton className="mt-4 h-9 w-40" />
        <Skeleton className="mt-3 h-4 w-48" />
      </div>
    </div>
  );
}
