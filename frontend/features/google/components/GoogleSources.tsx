"use client";

import { useLocale, useTranslations } from "next-intl";
import Link from "next/link";
import { useId } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Skeleton } from "@/components/ui/Skeleton";
import { PAGE_COLUMN } from "@/features/knowledge-bases/layout";
import type { Locale } from "@/i18n/config";
import { describeError } from "@/lib/notify";

import { connectorsHref } from "@/features/knowledge-bases/tabs";
import { useGoogleConnection, type GoogleConnectionApi } from "../useGoogleConnection";
import { useCan } from "@/lib/permissions/useCan";
import { useKbSources, type KbSources } from "../useKbSources";
import { AddGoogleSourceButton } from "./AddGoogleSourceButton";
import { SourceList } from "./SourceList";

/** Skeleton rows shaped like source rows while the first read is on its way. */
const SKELETON_ROWS = 3;

function LoadFailure({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  const t = useTranslations("google.sources");
  const locale = useLocale() as Locale;
  const { title, requestId } = describeError(error, locale);
  return (
    <InlineAlert title={t("loadFailed")} detail={requestId ? `${title} (${requestId})` : title}>
      <Button variant="link" className="mt-1" onClick={onRetry}>
        {t("retry")}
      </Button>
    </InlineAlert>
  );
}

function Body({
  orgId,
  kbId,
  sources,
  google,
  connected,
}: {
  orgId: string;
  kbId: string;
  sources: KbSources;
  google: GoogleConnectionApi;
  connected: boolean;
}) {
  const t = useTranslations("google.sources");
  const { state } = sources;
  if (state.status === "loading")
    return (
      <div aria-busy className="border-divider flex flex-col border-t">
        {Array.from({ length: SKELETON_ROWS }, (_, i) => (
          <Skeleton key={i} className="my-3 h-9 w-full" />
        ))}
      </div>
    );
  if (state.status === "error") return <LoadFailure error={state.error} onRetry={sources.reload} />;
  if (state.sources.length === 0)
    return connected ? <p className="text-muted-foreground text-sm">{t("empty")}</p> : null;
  return (
    <SourceList
      orgId={orgId}
      kbId={kbId}
      sources={state.sources}
      google={google}
      label={t("listLabel")}
      onChange={(next) => sources.change((all) => all.map((s) => (s.id === next.id ? next : s)))}
      onRemoved={(id) => sources.change((all) => all.filter((s) => s.id !== id))}
    />
  );
}

/**
 * The KB page's "Google sources" section, under the file list. Hidden when the server has no Google configuration
 * and the KB has no sources; without a connection it points to Settings and holds Add with that reason.
 */
/** What the section knows once its two reads are back: whether to show at all, and whether Add can work. */
function sectionFacts(google: GoogleConnectionApi, sources: KbSources) {
  const connection = google.state.status === "ready" ? google.state.connection : undefined;
  const count = sources.state.status === "ready" ? sources.state.sources.length : undefined;
  const connected = connection?.status === "connected";
  return {
    count,
    connected,
    hidden: connection !== undefined && !connection.configured && count === 0,
    /** Known not connected: say why Add is held and where to fix it. */
    unconnected: connection !== undefined && !connected,
  };
}

function NotConnected({ id, orgId }: { id: string; orgId: string }) {
  const t = useTranslations("google.sources");
  return (
    <p id={id} className="text-muted-foreground mb-4 text-sm">
      {t("notConnected")}{" "}
      <Link href={connectorsHref(orgId)} className="text-link underline">
        {t("openConnectors")}
      </Link>
    </p>
  );
}

export function GoogleSources({ orgId, kbId }: { orgId: string; kbId: string }) {
  const t = useTranslations("google.sources");
  const sources = useKbSources(orgId, kbId);
  // A reconnect (from Settings' popup or an `auth_required` row) changes the rows: read them again.
  const google = useGoogleConnection(orgId, { onConnected: sources.reload });
  const canManage = useCan("knowledge_bases.update");
  const reason = useId();
  const { count, connected, hidden, unconnected } = sectionFacts(google, sources);
  if (hidden) return null;
  return (
    <section aria-labelledby={`${reason}-title`} className={`${PAGE_COLUMN} pb-16`}>
      <div className="border-divider flex flex-col gap-3 border-t pt-6 pb-4 md:flex-row md:items-center md:justify-between">
        <h2 id={`${reason}-title`} className="flex items-baseline gap-2 text-base font-semibold">
          {t("title")}
          {count !== undefined && (
            <span className="tabular text-muted-foreground text-xs font-normal">{count}</span>
          )}
        </h2>
        {canManage && (
          <AddGoogleSourceButton
            orgId={orgId}
            kbId={kbId}
            disabled={!connected}
            describedBy={unconnected ? reason : undefined}
            onAdded={(source) => sources.change((all) => [source, ...all])}
          />
        )}
      </div>
      {canManage && unconnected && <NotConnected id={reason} orgId={orgId} />}
      <Body orgId={orgId} kbId={kbId} sources={sources} google={google} connected={connected} />
    </section>
  );
}
