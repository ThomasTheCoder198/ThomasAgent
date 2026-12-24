"use client";

import { Copy } from "lucide-react";
import { useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCopyWithToast } from "@/hooks/useCopyWithToast";

import { claudeCommand, KEY_PLACEHOLDER } from "../draft";

type Props = {
  slug: string;
  /** Undefined while the keys load. */
  endpointUrl?: string;
  index?: number;
};

/** The ready `claude mcp add` command with a `<key>` placeholder for the operator to fill. */
export function ConnectSection({ slug, endpointUrl, index }: Props) {
  const t = useTranslations("mcpServer");
  const copy = useCopyWithToast(t("copyFailed"));
  const command = endpointUrl === undefined ? undefined : claudeCommand(slug, endpointUrl);
  return (
    <SettingsSection
      index={index}
      title={t("connectTitle")}
      hint={t("connectHint", { placeholder: KEY_PLACEHOLDER })}
    >
      <div className="flex max-w-2xl flex-col gap-3">
        {command === undefined ? (
          <Skeleton role="status" aria-label={t("loading")} className="h-16 w-full" />
        ) : (
          <pre className="bg-card border-border tabular text-caption overflow-x-auto rounded-md border p-3 leading-relaxed break-all whitespace-pre-wrap">
            <code>{command}</code>
          </pre>
        )}
        <Button
          variant="outline"
          className="self-start"
          disabled={command === undefined}
          onClick={() => command && void copy(command, t("commandCopied"))}
        >
          <Copy aria-hidden />
          {t("commandCopy")}
        </Button>
      </div>
    </SettingsSection>
  );
}
