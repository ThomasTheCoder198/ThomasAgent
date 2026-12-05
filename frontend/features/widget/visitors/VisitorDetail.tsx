"use client";

import { ArrowLeft, Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/ui/Button";
import { ConfirmDelete } from "@/features/knowledge-bases/components/ConfirmDelete";
import type { Locale } from "@/i18n/config";
import type { WidgetConversation, WidgetVisitor } from "@/lib/core/types";
import { formatCost, formatDateTime } from "@/lib/format";

import { useCan } from "@/lib/permissions/useCan";

import { eraseVisitor, getVisitorConversation, listVisitorConversations } from "../api";
import { visitorLabel } from "./label";
import { RemoteBoundary } from "./RemoteBoundary";
import { Transcript } from "./Transcript";
import { useRemote } from "./useConversations";

type Props = {
  orgId: string;
  agentId: string;
  visitor: WidgetVisitor;
  onBack: () => void;
  onErased: () => void;
};

function BackButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Button variant="ghost" size="sm" className="-ml-2 min-h-11 self-start md:min-h-0" onClick={onClick}>
      <ArrowLeft aria-hidden />
      {label}
    </Button>
  );
}

function ConversationTranscript({
  orgId,
  agentId,
  visitorId,
  conversation,
  onBack,
}: {
  orgId: string;
  agentId: string;
  visitorId: string;
  conversation: WidgetConversation;
  onBack: () => void;
}) {
  const t = useTranslations("widget.visitors");
  const { state, reload } = useRemote(
    (locale) => getVisitorConversation(orgId, agentId, visitorId, conversation.id, locale),
    `${orgId}/${agentId}/${visitorId}/${conversation.id}`,
  );
  return (
    <div className="flex flex-col gap-4">
      <BackButton label={t("backToConversations")} onClick={onBack} />
      <h3 className="text-base font-semibold break-words">{conversation.title}</h3>
      <RemoteBoundary state={state} onRetry={reload} failedTitle={t("transcriptFailed")}>
        {(data) =>
          (data.messages ?? []).length === 0 ? (
            <p className="text-muted-foreground text-sm">{t("noMessages")}</p>
          ) : (
            <Transcript conversation={data} />
          )
        }
      </RemoteBoundary>
    </div>
  );
}

export function VisitorDetail({ orgId, agentId, visitor, onBack, onErased }: Props) {
  const t = useTranslations("widget.visitors");
  const locale = useLocale() as Locale;
  const [open, setOpen] = useState<WidgetConversation | null>(null);
  const canErase = useCan("conversations.delete");
  const [confirming, setConfirming] = useState(false);
  const { state, reload } = useRemote(
    (l) => listVisitorConversations(orgId, agentId, visitor.id, l),
    `${orgId}/${agentId}/${visitor.id}`,
  );

  if (open)
    return (
      <ConversationTranscript
        orgId={orgId}
        agentId={agentId}
        visitorId={visitor.id}
        conversation={open}
        onBack={() => setOpen(null)}
      />
    );

  return (
    <div className="flex flex-col gap-4">
      <BackButton label={t("backToVisitors")} onClick={onBack} />
      <div>
        <h3 className="text-base font-semibold break-all">{visitorLabel(visitor)}</h3>
        {visitor.name && visitor.email && (
          <p className="text-muted-foreground text-sm break-all">{visitor.email}</p>
        )}
        <p className="text-muted-foreground tabular text-caption mt-1">
          {t("lastSeen", { when: formatDateTime(visitor.lastSeenAt, locale) })}
          {visitor.spendUsd !== undefined &&
            ` · ${t("spend", { amount: formatCost(visitor.spendUsd, locale) })}`}
        </p>
      </div>
      <RemoteBoundary state={state} onRetry={reload} failedTitle={t("conversationsFailed")}>
        {({ items }) =>
          items.length === 0 ? (
            <p className="text-muted-foreground text-sm">{t("noConversations")}</p>
          ) : (
            <ul aria-label={t("conversationsTitle")} className="border-divider border-t">
              {items.map((c) => (
                <li key={c.id} className="border-divider border-b">
                  <Button
                    variant="ghost"
                    onClick={() => setOpen(c)}
                    className="hover:bg-muted h-auto min-h-11 w-full items-baseline justify-between gap-4 rounded-none px-1 py-3 text-left whitespace-normal"
                  >
                    <span className="min-w-0 text-sm font-medium break-words">{c.title}</span>
                    <span className="text-muted-foreground text-caption shrink-0">
                      {formatDateTime(c.updatedAt, locale)}
                    </span>
                  </Button>
                </li>
              ))}
            </ul>
          )
        }
      </RemoteBoundary>
      {canErase && (
        <div className="border-divider border-t pt-4">
          <p className="text-muted-foreground mb-3 text-sm">{t("eraseHint")}</p>
          <Button variant="destructive" onClick={() => setConfirming(true)}>
            <Trash2 aria-hidden />
            {t("erase")}
          </Button>
        </div>
      )}
      {confirming && (
        <ConfirmDelete
          onOpenChange={setConfirming}
          title={t("eraseConfirmTitle")}
          body={t("eraseConfirmBody")}
          successMessage={t("erased")}
          onConfirm={async () => {
            await eraseVisitor(orgId, agentId, visitor.id, locale);
            onErased();
          }}
        />
      )}
    </div>
  );
}
