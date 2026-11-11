import { getTranslations } from "next-intl/server";

import { ConnectedNotice } from "@/features/tools/composio/ConnectedNotice";

/**
 * Where Composio sends the user after authorizing. It takes no parameter and never redirects: it only says the
 * account is connected and tells the page that opened this window to look again.
 */
export default async function ComposioConnectedPage() {
  const t = await getTranslations("composio");
  return (
    <main className="flex min-h-dvh flex-col items-center justify-center gap-2 px-4 text-center">
      <h1 className="font-serif text-2xl font-medium">{t("connectedPageTitle")}</h1>
      <p className="text-muted-foreground">{t("connectedPageBody")}</p>
      <ConnectedNotice />
    </main>
  );
}
