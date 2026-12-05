"use client";

import { Plus } from "lucide-react";
import { useTranslations } from "next-intl";
import { useRef, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { useCan } from "@/lib/permissions/useCan";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Skeleton } from "@/components/ui/Skeleton";
import type { McpKey } from "@/lib/core/types";

import type { McpKeysState } from "../useMcpKeys";
import { KeyTable } from "./KeyTable";

type Props = {
  state: Extract<McpKeysState, { status: "loading" | "ready" }>;
  onCreate: (opener: RefObject<HTMLElement | null>) => void;
  onEdit: (key: McpKey, opener: RefObject<HTMLElement | null>) => void;
  onRevoke: (key: McpKey, opener: RefObject<HTMLElement | null>) => void;
  index?: number;
};

const SKELETON_ROWS = 3;

/** The tab's one primary button and the key table; Create is disabled, with the reason, while the listener is off. */
export function KeysSection({ state, onCreate, onEdit, onRevoke, index }: Props) {
  const t = useTranslations("mcpServer");
  const canCreate = useCan("mcp_keys.create");
  const off = state.status === "ready" && !state.data.serverEnabled;
  const createButton = useRef<HTMLButtonElement>(null);
  const reasonId = "mcp-create-reason";
  return (
    <SettingsSection
      index={index}
      title={t("keysTitle")}
      hint={t("keysHint")}
      action={
        canCreate ? (
          <div className="flex flex-col items-start gap-2">
            <Button
              ref={createButton}
              onClick={() => onCreate(createButton)}
              disabled={state.status !== "ready" || off}
              aria-describedby={off ? reasonId : undefined}
            >
              <Plus aria-hidden />
              {t("create")}
            </Button>
            {off && (
              <p id={reasonId} className="text-muted-foreground text-caption">
                {t("createDisabled")}
              </p>
            )}
          </div>
        ) : undefined
      }
    >
      {state.status === "loading" ? (
        <div role="status" aria-label={t("loading")} className="flex flex-col gap-3">
          {Array.from({ length: SKELETON_ROWS }, (_, i) => (
            <Skeleton key={i} className="h-12 w-full" />
          ))}
        </div>
      ) : state.data.items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{t("empty")}</p>
      ) : (
        <KeyTable keys={state.data.items} onEdit={onEdit} onRevoke={onRevoke} />
      )}
    </SettingsSection>
  );
}
