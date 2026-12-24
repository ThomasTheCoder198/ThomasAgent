import { getTranslations } from "next-intl/server";
import type { ReactNode } from "react";

/** A route's loading state, announced once as a status: the skeleton shapes inside are decoration. */
export async function LoadingStatus({ children }: { children: ReactNode }) {
  const t = await getTranslations("common");
  return (
    <div role="status" aria-busy="true" className="h-full overflow-y-auto">
      <span className="sr-only">{t("loading")}</span>
      {children}
    </div>
  );
}
