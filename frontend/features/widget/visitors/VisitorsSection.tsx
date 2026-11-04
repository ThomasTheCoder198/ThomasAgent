"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { SettingsSection } from "@/components/ui/SettingsSection";
import type { WidgetVisitor } from "@/lib/core/types";

import { VisitorDetail } from "./VisitorDetail";
import { VisitorList } from "./VisitorList";
import { useVisitorPages } from "./useVisitorPages";

type Props = { orgId: string; agentId: string; index?: number };

/** Who talked to the widget: a visitor opens into their conversations, a conversation into its read-only transcript. */
export function VisitorsSection({ orgId, agentId, index }: Props) {
  const t = useTranslations("widget.visitors");
  const pages = useVisitorPages(orgId, agentId);
  const [open, setOpen] = useState<WidgetVisitor | null>(null);
  return (
    <SettingsSection index={index} title={t("title")} hint={t("hint")}>
      {open ? (
        <VisitorDetail
          orgId={orgId}
          agentId={agentId}
          visitor={open}
          onBack={() => setOpen(null)}
          onErased={() => {
            pages.remove(open.id);
            setOpen(null);
          }}
        />
      ) : (
        <VisitorList state={pages.state} onOpen={setOpen} onMore={pages.more} onRetry={pages.reload} />
      )}
    </SettingsSection>
  );
}
