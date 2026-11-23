import { getTranslations } from "next-intl/server";

import { GoogleConnectedNotice } from "@/features/google/components/GoogleConnectedNotice";
import { GOOGLE_CONNECTED_STATUS } from "@/features/google/contract";

/**
 * Where core sends the Google popup after the OAuth callback (`CORE_GOOGLE_CONNECTED_URL`, with `status` and, on
 * failure, the catalog `code`). It says how it ended, tells its opener, and closes; it never redirects.
 */
export default async function GoogleConnectedPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string; code?: string }>;
}) {
  const { status = "", code } = await searchParams;
  const t = await getTranslations("google.connectedPage");
  const ok = status === GOOGLE_CONNECTED_STATUS;
  return (
    <main className="flex min-h-dvh flex-col items-center justify-center gap-2 px-4 text-center">
      <h1 className="font-serif text-2xl font-medium">{t(ok ? "title" : "failedTitle")}</h1>
      <p className="text-muted-foreground">{t(ok ? "body" : "failedBody")}</p>
      {!ok && code && <p className="tabular text-muted-foreground text-xs">{code}</p>}
      <GoogleConnectedNotice status={status} code={code} />
    </main>
  );
}
