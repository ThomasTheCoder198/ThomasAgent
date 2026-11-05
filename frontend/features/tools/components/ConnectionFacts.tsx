"use client";
import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import type { SigningKeys } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
export function ConnectionFacts({
  audience,
  jwksUrl,
  keys,
}: {
  audience: string;
  jwksUrl: string;
  keys: SigningKeys["keys"];
}) {
  const t = useTranslations("tools"),
    notify = useNotify();
  const current = keys.find((key) => key.current);
  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      notify.success(t("copied"));
    } catch {
      notify.problem(t("copyFailed"));
    }
  }
  const rows = [
    { label: t("audience"), value: audience },
    { label: t("jwks"), value: jwksUrl },
    { label: t("currentKey"), value: current?.publicKey, kid: current?.kid },
  ];
  return (
    <>
      <dl className="divide-divider divide-y">
        {rows.map((row) => (
          <div key={row.label} className="grid min-w-0 gap-4 py-5 lg:grid-cols-[1fr_2fr] lg:gap-8">
            <dt className="font-medium">{row.label}</dt>
            <dd className="flex min-w-0 flex-wrap items-start gap-3">
              <div className="min-w-0 flex-1">
                <p className="font-mono text-sm break-all">{row.value ?? t("unavailable")}</p>
                {row.kid && <p className="text-muted-foreground font-mono text-xs break-all">{row.kid}</p>}
              </div>
              {row.value && (
                <Button
                  variant="outline"
                  aria-label={t("copy", { label: row.label })}
                  onClick={() => {
                    if (row.value) void copy(row.value);
                  }}
                >
                  {t("copy", { label: row.label })}
                </Button>
              )}
            </dd>
          </div>
        ))}
      </dl>
      {jwksUrl.startsWith("/") && <p className="text-muted-foreground text-sm">{t("jwksHint")}</p>}
      {keys.some((key) => !key.current) && (
        <div className="mt-4">
          <p className="text-sm">{t("previousKeys")}</p>
          <ul>
            {keys
              .filter((key) => !key.current)
              .map((key) => (
                <li key={key.kid} className="text-muted-foreground font-mono text-xs break-all">
                  {key.kid}
                </li>
              ))}
          </ul>
        </div>
      )}
    </>
  );
}
