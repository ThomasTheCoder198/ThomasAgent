import { getTranslations } from "next-intl/server";

import { BrandMark } from "@/components/BrandMark";
import { OsTitlebar, OsWindow, OsWindowBody } from "@/components/ui/OsWindow";
import { LoginForm } from "@/features/auth/LoginForm";
import { LoginOptions } from "@/features/auth/LoginOptions";
import { safeNext } from "@/features/auth/paths";
import { getAuthProviders } from "@/features/auth/providers";
import { PreferencesMenu } from "@/features/preferences/PreferencesMenu";

/** A repeated query parameter arrives as an array; neither value is what a link from this app would carry. */
const single = (value: string | string[] | undefined) => (typeof value === "string" ? value : undefined);

/** The login hero introduces the product above its focused sign-in window. */
export default async function LoginPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string | string[]; error?: string | string[] }>;
}) {
  const t = await getTranslations("auth");
  const { next, error } = await searchParams;
  const providers = await getAuthProviders();
  return (
    <main className="os-login-page flex min-h-dvh flex-col">
      <header className="flex h-14 shrink-0 items-center justify-between px-4 md:px-6 lg:px-8">
        <BrandMark label="ThomasAgent" />
        <PreferencesMenu />
      </header>
      {/* The bottom padding offsets the header, so the form sits on the optical centre of the viewport. */}
      <section className="animate-rise mx-auto flex w-full max-w-sm flex-1 flex-col justify-center px-4 pt-8 pb-16 md:pb-20">
        <h1 className="text-hero font-serif font-medium">{t("title")}</h1>
        <p className="text-muted-foreground mt-3 mb-8">{t("subtitle")}</p>
        <OsWindow>
          <OsTitlebar title={t("windowTitle")} />
          <OsWindowBody>
            <LoginOptions google={providers.google} error={single(error)}>
              <LoginForm next={safeNext(single(next))} />
            </LoginOptions>
          </OsWindowBody>
        </OsWindow>
      </section>
    </main>
  );
}
