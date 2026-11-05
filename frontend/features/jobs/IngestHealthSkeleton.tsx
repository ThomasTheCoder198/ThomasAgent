import { useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";

/** A ruled ingest-health section shaped like its title, status counts and oldest waiting file. */
export function IngestHealthSkeleton() {
  const t = useTranslations("jobs.ingest");
  return (
    <section role="status" aria-busy className="border-divider border-t pt-6">
      <span className="sr-only">{t("loading")}</span>
      <div aria-hidden>
        <Skeleton className="h-6 w-40" />
        <Skeleton className="mt-2 h-4 w-56 max-w-full" />
        <div className="mt-4 flex flex-wrap gap-x-6 gap-y-3">
          {Array.from({ length: 4 }, (_, index) => (
            <Skeleton key={index} className="h-7 w-24" />
          ))}
        </div>
        <Skeleton className="mt-3 h-4 w-56 max-w-full" />
      </div>
    </section>
  );
}
