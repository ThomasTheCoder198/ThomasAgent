"use client";

import { ExternalLink, FileText, MoreHorizontal, RotateCw, Sheet, Trash2 } from "lucide-react";
import { useFormatter, useLocale, useNow, useTranslations } from "next-intl";
import { useRef, useState } from "react";

import { Orb } from "@/components/Orb";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { ConfirmDelete } from "@/features/knowledge-bases/components/ConfirmDelete";
import { kbFileAnchor } from "@/features/knowledge-bases/components/FileRow";
import { INLINE_ORB_SIZE } from "@/features/knowledge-bases/layout";
import type { Locale } from "@/i18n/config";
import { errorDefinitions, type ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { deleteKbSource, syncKbSource } from "../api";
import { useCan } from "@/lib/permissions/useCan";
import { driveUrl, type KbSource } from "../contract";
import type { GoogleConnectionApi } from "../useGoogleConnection";
import { ConnectButton } from "./GoogleConnectCard";

/** The same badges as uploaded files: the state in words, colour only reinforcing it; syncing is work, so it has an orb. */
export function SourceStatusBadge({ source }: { source: KbSource }) {
  const t = useTranslations("google.sources.status");
  const label = t(source.status);
  if (source.status === "syncing")
    return (
      <Badge data-testid="source-status" className="pl-1">
        <Orb state="working" size={INLINE_ORB_SIZE} />
        {label}
      </Badge>
    );
  const variant = { ready: "success", failed: "destructive", auth_required: "warning" } as const;
  return (
    <Badge data-testid="source-status" variant={variant[source.status]}>
      {label}
    </Badge>
  );
}

/** "synced 5 minutes ago" moves on its own; a minute is the finest step the words show. */
const NOW_TICK_MS = 60_000;

function useSyncedText() {
  const t = useTranslations("google.sources");
  const format = useFormatter();
  const now = useNow({ updateInterval: NOW_TICK_MS });
  return (source: KbSource) => {
    const kind = t(source.kind === "google_doc" ? "kindDoc" : "kindSheet");
    const when = source.lastSyncedAt
      ? t("syncedAgo", { time: format.relativeTime(new Date(source.lastSyncedAt), now) })
      : t("neverSynced");
    return `${kind} · ${when}`;
  };
}

type RowProps = {
  orgId: string;
  kbId: string;
  source: KbSource;
  google: GoogleConnectionApi;
  onChange: (source: KbSource) => void;
  onRemoved: (id: string) => void;
};

function RowMenu({ orgId, kbId, source, onChange, onRemoved }: Omit<RowProps, "google">) {
  const t = useTranslations("google");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [confirming, setConfirming] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  async function sync() {
    try {
      await syncKbSource(orgId, kbId, source.id, locale);
      onChange({ ...source, status: "syncing", errorCode: null });
      notify.info(t("toast.syncing", { name: source.name }));
    } catch (error) {
      notify.error(error);
    }
  }
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            variant="ghost"
            size="icon-sm"
            aria-label={t("sources.actions", { name: source.name })}
            title={t("sources.actions", { name: source.name })}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={source.status === "syncing"} onSelect={() => void sync()}>
            <RotateCw aria-hidden />
            {t("sources.sync")}
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <a href={driveUrl(source)} target="_blank" rel="noopener noreferrer">
              <ExternalLink aria-hidden />
              {t("sources.openInGoogle")}
            </a>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setConfirming(true)}>
            <Trash2 aria-hidden />
            {t("sources.remove")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {confirming && (
        <ConfirmDelete
          onOpenChange={setConfirming}
          title={t("sources.removeTitle", { name: source.name })}
          body={t("sources.removeBody")}
          successMessage={t("toast.removed", { name: source.name })}
          confirmLabel={t("sources.remove")}
          cancelLabel={t("sources.cancel")}
          returnFocusRef={trigger}
          onConfirm={async () => {
            await deleteKbSource(orgId, kbId, source.id, locale);
            onRemoved(source.id);
          }}
        />
      )}
    </>
  );
}

/** The catalog sentence for a failed row's code, beside the code itself in mono. */
const failureText = (code: string | null, locale: Locale) =>
  code ? (errorDefinitions[code as ErrorCode]?.message[locale] ?? "") : "";

/**
 * A ruled row on the file list's grid: Drive glyph by kind, the name (linking to its ingested file above), a mono
 * meta line, the status, and one menu. An `auth_required` row carries the reconnect itself: it is the only fix.
 */
function SourceRow(props: RowProps) {
  const { source, google } = props;
  const locale = useLocale() as Locale;
  const synced = useSyncedText();
  // Sync, remove and reconnect change the KB (`knowledge_bases.update`); a reader only sees the rows.
  const canManage = useCan("knowledge_bases.update");
  const name = source.fileId ? (
    <a href={`#${kbFileAnchor(source.fileId)}`} className="hover:underline">
      {source.name}
    </a>
  ) : (
    source.name
  );
  return (
    <li className="border-divider grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2 border-b px-3 py-3 md:grid-cols-[minmax(0,1fr)_14rem_2.75rem] md:gap-x-6">
      <span className="flex min-w-0 items-start gap-2">
        {source.kind === "google_sheet" ? (
          <Sheet aria-hidden className="text-muted-foreground mt-0.5 size-4 shrink-0" />
        ) : (
          <FileText aria-hidden className="text-muted-foreground mt-0.5 size-4 shrink-0" />
        )}
        <span className="flex min-w-0 flex-col">
          <span className="text-body truncate font-semibold" title={source.name}>
            {name}
          </span>
          <span className="tabular text-muted-foreground truncate text-xs">
            {source.status === "failed"
              ? failureText(source.errorCode, locale) || synced(source)
              : synced(source)}
          </span>
        </span>
      </span>
      <span className="col-start-1 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 md:col-start-auto">
        <SourceStatusBadge source={source} />
        {source.status === "failed" && source.errorCode && (
          <span className="tabular text-destructive text-xs">{source.errorCode}</span>
        )}
        {canManage && source.status === "auth_required" && (
          <ConnectButton google={google} reconnect variant="link" />
        )}
      </span>
      <span className="col-start-2 row-span-2 row-start-1 flex justify-end md:col-start-auto md:row-span-1 md:row-start-auto">
        {canManage && <RowMenu {...props} />}
      </span>
    </li>
  );
}

export function SourceList({
  orgId,
  kbId,
  sources,
  google,
  onChange,
  onRemoved,
  label,
}: Omit<RowProps, "source"> & { sources: KbSource[]; label: string }) {
  return (
    <ul aria-label={label} className="border-divider border-t">
      {sources.map((source) => (
        <SourceRow
          key={source.id}
          orgId={orgId}
          kbId={kbId}
          source={source}
          google={google}
          onChange={onChange}
          onRemoved={onRemoved}
        />
      ))}
    </ul>
  );
}
