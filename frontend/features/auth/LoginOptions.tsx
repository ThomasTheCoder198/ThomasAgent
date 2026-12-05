import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Locale } from "@/i18n/config";

import { GoogleSignIn } from "./GoogleSignIn";
import { loginErrorMessage } from "./loginError";

/**
 * Members sign in with Google (the main path, so it comes first); the owner's password form follows a quiet divider.
 * Without Google configured the form stands alone. A failed Google sign-in (`error`) is explained above both.
 */
export function LoginOptions({
  google,
  error,
  children,
}: {
  google: boolean;
  error?: string;
  children: ReactNode;
}) {
  const t = useTranslations("auth");
  const locale = useLocale() as Locale;
  const message = loginErrorMessage(error, locale);
  return (
    <div className="flex flex-col gap-4">
      {message && <InlineAlert title={message} />}
      {google && (
        <>
          <GoogleSignIn />
          <div className="text-muted-foreground flex items-center gap-3 text-xs" role="separator">
            <span aria-hidden className="bg-border h-px flex-1" />
            {t("or")}
            <span aria-hidden className="bg-border h-px flex-1" />
          </div>
        </>
      )}
      {children}
    </div>
  );
}
