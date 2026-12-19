"use client";

import { Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { SaveBar } from "@/components/ui/SaveBar";
import { ConfirmDelete } from "@/features/knowledge-bases/components/ConfirmDelete";
import type { Locale } from "@/i18n/config";
import type { Loaded } from "@/lib/api/loaded";
import type { Widget } from "@/lib/core/types";
import { useCan } from "@/lib/permissions/useCan";
import { useNotify } from "@/lib/useNotify";

import { deleteWidget, putWidget } from "../api";
import { defaultInput } from "../draft";
import { WidgetPreview } from "../preview/WidgetPreview";
import { useWidgetDraft } from "../useWidgetDraft";
import { VisitorsSection } from "../visitors/VisitorsSection";
import { EmbedSection } from "./EmbedSection";
import { WidgetForm } from "./WidgetForm";

type Props = {
  orgId: string;
  agentId: string;
  /** The Agent's name, shown in the bot preview header. */
  agentName: string;
  /** `data: null` is an Agent without a widget. */
  widget: Loaded<Widget | null>;
  /** Lets the page guard navigation while settings are unsaved. */
  onStateChange?: (dirty: boolean, saving: boolean) => void;
};

function EmptyState({
  onCreated,
  orgId,
  agentId,
}: {
  orgId: string;
  agentId: string;
  onCreated: (w: Widget) => void;
}) {
  const t = useTranslations("widget");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const router = useRouter();
  // Creating the widget is `widget.create`; a reader sees that there is none, without the button.
  const canCreate = useCan("widget.create");
  const [pending, setPending] = useState(false);

  async function create() {
    setPending(true);
    try {
      onCreated(await putWidget(orgId, agentId, defaultInput(locale), locale));
      notify.success(t("created"));
      router.refresh();
    } catch (err) {
      notify.error(err);
    } finally {
      setPending(false);
    }
  }

  return (
    <SettingsSection title={t("emptyTitle")} hint={t("emptyBody")}>
      {canCreate && (
        <Button pending={pending} onClick={() => void create()}>
          {t("emptyAction")}
        </Button>
      )}
    </SettingsSection>
  );
}

function LoadFailed({ message, requestId }: { message: string; requestId?: string }) {
  const t = useTranslations("widget");
  const common = useTranslations("common");
  const router = useRouter();
  return (
    <SettingsSection title={t("tabLabel")}>
      <div className="flex flex-col gap-3">
        <InlineAlert title={t("loadFailed")} detail={message}>
          {requestId && (
            <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
              {common("requestIdLabel")}: <span>{requestId}</span>
            </p>
          )}
        </InlineAlert>
        <Button variant="outline" className="self-start" onClick={() => router.refresh()}>
          {common("retry")}
        </Button>
      </div>
    </SettingsSection>
  );
}

function DeleteSection({
  orgId,
  agentId,
  onDeleted,
}: {
  orgId: string;
  agentId: string;
  onDeleted: () => void;
}) {
  const t = useTranslations("widget");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const [open, setOpen] = useState(false);
  return (
    <SettingsSection alignControl index={7} title={t("deleteTitle")} hint={t("deleteHint")}>
      <Button variant="destructive" onClick={() => setOpen(true)}>
        <Trash2 aria-hidden />
        {t("delete")}
      </Button>
      {open && (
        <ConfirmDelete
          onOpenChange={setOpen}
          title={t("deleteConfirmTitle")}
          body={t("deleteConfirmBody")}
          successMessage={t("deleted")}
          onConfirm={async () => {
            await deleteWidget(orgId, agentId, locale);
            onDeleted();
            router.refresh();
          }}
        />
      )}
    </SettingsSection>
  );
}

function WidgetEditor({
  orgId,
  agentId,
  agentName,
  initial,
  onDeleted,
  onStateChange,
}: {
  orgId: string;
  agentId: string;
  agentName: string;
  initial: Widget;
  onDeleted: () => void;
  onStateChange?: Props["onStateChange"];
}) {
  const draft = useWidgetDraft(orgId, agentId, initial);
  const canUpdate = useCan("widget.update");
  const canDelete = useCan("widget.delete");
  const canSeeVisitors = useCan("conversations.read");
  useEffect(() => {
    onStateChange?.(draft.dirty, draft.saving);
    return () => onStateChange?.(false, false);
  }, [draft.dirty, draft.saving, onStateChange]);
  return (
    <>
      <fieldset disabled={draft.saving || !canUpdate} className="contents">
        <WidgetForm draft={draft} todaySpendUsd={draft.saved.todaySpendUsd} />
        <EmbedSection
          orgId={orgId}
          agentId={agentId}
          snippet={draft.saved.embedSnippet}
          live={draft.saved.enabled && draft.saved.allowedOrigins.length > 0}
          onRotated={draft.adoptKey}
          index={5}
        />
        {canSeeVisitors && <VisitorsSection orgId={orgId} agentId={agentId} index={6} />}
        {canDelete && <DeleteSection orgId={orgId} agentId={agentId} onDeleted={onDeleted} />}
      </fieldset>
      <WidgetPreview orgId={orgId} agentId={agentId} agentName={agentName} fields={draft.fields} />
      {canUpdate && (
        <SaveBar
          dirty={draft.dirty}
          canSave={draft.valid}
          saving={draft.saving}
          onSave={() => void draft.save()}
          onDiscard={draft.discard}
        />
      )}
    </>
  );
}

function LoadedWidgetTab({
  orgId,
  agentId,
  agentName,
  initial,
  onStateChange,
}: Omit<Props, "widget"> & { initial: Widget | null }) {
  const [widget, setWidget] = useState(initial);
  if (!widget) return <EmptyState orgId={orgId} agentId={agentId} onCreated={setWidget} />;
  return (
    <WidgetEditor
      key={widget.id}
      orgId={orgId}
      agentId={agentId}
      agentName={agentName}
      initial={widget}
      onDeleted={() => setWidget(null)}
      onStateChange={onStateChange}
    />
  );
}

/** Mount the editable state only after a successful load, including a recovered Retry. */
export function WidgetTab({ widget, ...props }: Props) {
  if (!widget.ok) return <LoadFailed message={widget.message} requestId={widget.requestId} />;
  return <LoadedWidgetTab {...props} initial={widget.data} />;
}
