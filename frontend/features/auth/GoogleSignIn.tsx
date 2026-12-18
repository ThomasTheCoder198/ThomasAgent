import { useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";

import { GoogleMark } from "./GoogleMark";
import { AUTH_PATHS } from "./paths";

/** A plain link, not a fetch: core answers with a redirect to Google and sets its nonce cookie on that navigation. */
export function GoogleSignIn() {
  const t = useTranslations("auth");
  return (
    <Button asChild variant="outline" size="lg" className="bg-field w-full gap-3">
      <a href={AUTH_PATHS.googleStart}>
        <GoogleMark className="size-5" />
        {t("google")}
      </a>
    </Button>
  );
}
