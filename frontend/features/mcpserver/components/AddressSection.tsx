"use client";

import { Copy } from "lucide-react";
import { useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCopyWithToast } from "@/hooks/useCopyWithToast";

type Props = {
  /** Undefined while the keys load. */
  endpointUrl?: string;
  serverEnabled?: boolean;
  index?: number;
};

/** Where an outside app connects: the Agent's MCP endpoint, and one line when the platform listener is off. */
export function AddressSection({ endpointUrl, serverEnabled, index }: Props) {
  const t = useTranslations("mcpServer");
  const copy = useCopyWithToast(t("copyFailed"));
  return (
    <SettingsSection index={index} title={t("addressTitle")} hint={t("addressHint")}>
      <div className="flex max-w-2xl flex-col gap-3">
        {endpointUrl === undefined ? (
          <Skeleton role="status" aria-label={t("loading")} className="h-12 w-full" />
        ) : (
          <pre className="bg-card border-border tabular text-caption overflow-x-auto rounded-md border p-3 leading-relaxed break-all whitespace-pre-wrap">
            <code>{endpointUrl}</code>
          </pre>
        )}
        {serverEnabled === false && <p className="text-muted-foreground text-caption">{t("serverOff")}</p>}
        <Button
          variant="outline"
          className="self-start"
          disabled={endpointUrl === undefined}
          onClick={() => endpointUrl && void copy(endpointUrl, t("addressCopied"))}
        >
          <Copy aria-hidden />
          {t("addressCopy")}
        </Button>
      </div>
    </SettingsSection>
  );
}
