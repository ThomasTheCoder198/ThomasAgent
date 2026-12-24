import Link from "next/link";
import { getTranslations } from "next-intl/server";
import { EmptyState } from "@/features/shell/EmptyState";
import { TOOLS_ROUTE } from "@/features/tools/contract";
export default async function NotFound() {
  const t = await getTranslations("tools");
  return (
    <EmptyState title={t("missing")} body={t("missingBody")} line="app">
      <Link href={TOOLS_ROUTE} className="text-link inline-flex min-h-11 items-center font-medium">
        {t("back")}
      </Link>
    </EmptyState>
  );
}
