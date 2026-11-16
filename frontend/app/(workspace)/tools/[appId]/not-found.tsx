import Link from "next/link";
import { getTranslations } from "next-intl/server";
import { EmptyState } from "@/features/shell/EmptyState";
export default async function NotFound() {
  const t = await getTranslations("tools");
  return (
    <EmptyState title={t("missing")} body={t("missingBody")} line="app">
      <Link href="/tools" className="text-link inline-flex min-h-11 items-center font-medium">
        {t("back")}
      </Link>
    </EmptyState>
  );
}
