"use client";

import { HardDrive } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Skeleton } from "@/components/ui/Skeleton";
import { ConfirmDelete } from "@/features/knowledge-bases/components/ConfirmDelete";
import type { Locale } from "@/i18n/config";
import { describeError } from "@/lib/notify";
import { formatDateTime } from "@/lib/format";

import { GOOGLE_SETTINGS_ANCHOR, type GoogleConnection } from "../contract";
import { useGoogleConnection, type GoogleConnectionApi } from "../useGoogleConnection";

/** Connect / Reconnect, with the wait for the popup and the link a blocked popup leaves behind. */
export function ConnectButton({
  google,
  reconnect = false,
  describedBy,
  disabled = false,
  variant = "secondary",
}: {
  google: GoogleConnectionApi;
  reconnect?: boolean;
  describedBy?: string;
  disabled?: boolean;
  variant?: "secondary" | "link";
}) {
  const t = useTranslations("google");
  return (
    <span className="flex flex-col items-start gap-2">
      <Button
        variant={variant}
        className="max-md:w-full"
        disabled={disabled}
        pending={google.connecting}
        aria-describedby={describedBy}
        onClick={() => void google.connect()}
      >
        {google.connecting ? t("waiting") : t(reconnect ? "reconnect" : "connect")}
      </Button>
      {google.fallbackUrl && (
        <a href={google.fallbackUrl} target="_blank" rel="noreferrer" className="text-link text-sm underline">
          {t("fallback")}
        </a>
      )}
    </span>
  );
}

function Connected({ connection, google }: { connection: GoogleConnection; google: GoogleConnectionApi }) {
  const t = useTranslations("google");
  const locale = useLocale();
  const [confirming, setConfirming] = useState(false);
  return (
    <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
      <p className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <Badge variant="success">{t("connectedBadge")}</Badge>
        <HardDrive aria-hidden className="text-muted-foreground size-4 shrink-0" />
        <span className="min-w-0 truncate" title={connection.email ?? undefined}>
          {connection.email}
        </span>
        {connection.connectedAt && (
          <span className="tabular text-muted-foreground text-xs">
            {t("connectedSince", { date: formatDateTime(connection.connectedAt, locale) })}
          </span>
        )}
      </p>
      <Button variant="ghost" className="text-destructive max-md:w-full" onClick={() => setConfirming(true)}>
        {t("disconnect")}
      </Button>
      {confirming && (
        <ConfirmDelete
          onOpenChange={setConfirming}
          title={t("disconnectDialog.title")}
          body={t("disconnectDialog.body", { email: connection.email ?? "" })}
          successMessage={t("toast.disconnected")}
          confirmLabel={t("disconnectDialog.confirm")}
          cancelLabel={t("disconnectDialog.cancel")}
          onConfirm={google.disconnect}
        />
      )}
    </div>
  );
}

function NotConfigured({ google }: { google: GoogleConnectionApi }) {
  const t = useTranslations("google");
  const reason = useId();
  return (
    <div className="flex flex-col gap-3">
      {/* A deployment fact, not a failure: muted text, no error colour. */}
      <p id={reason} className="text-muted-foreground text-sm">
        {t("notConfigured")}
      </p>
      <ConnectButton google={google} disabled describedBy={reason} />
    </div>
  );
}

function Revoked({ google }: { google: GoogleConnectionApi }) {
  const t = useTranslations("google");
  return (
    <div className="flex flex-col items-start gap-3">
      <Badge variant="warning">{t("revokedBadge")}</Badge>
      <p className="text-muted-foreground text-sm">{t("revokedBody")}</p>
      <ConnectButton google={google} reconnect />
    </div>
  );
}

function ConnectionBody({ google }: { google: GoogleConnectionApi }) {
  const t = useTranslations("google");
  const locale = useLocale() as Locale;
  const { state } = google;
  if (state.status === "loading") return <Skeleton aria-busy className="h-9 w-full max-w-md" />;
  if (state.status === "error") {
    const { title, requestId } = describeError(state.error, locale);
    return (
      <InlineAlert title={t("loadFailed")} detail={requestId ? `${title} (${requestId})` : title}>
        <Button variant="link" className="mt-1" onClick={google.reload}>
          {t("retry")}
        </Button>
      </InlineAlert>
    );
  }
  const { connection } = state;
  if (!connection.configured) return <NotConfigured google={google} />;
  if (connection.status === "connected") return <Connected connection={connection} google={google} />;
  if (connection.status === "revoked") return <Revoked google={google} />;
  return <ConnectButton google={google} />;
}

/**
 * The Settings → org tab row for the org's one Google connection (R11): a ruled `SettingsSection`, no card. Only the
 * org tab shows it; the platform tab has nothing for Google.
 */
export function GoogleConnectCard({ orgId, index }: { orgId: string; index?: number }) {
  const t = useTranslations("google");
  const google = useGoogleConnection(orgId);
  return (
    <SettingsSection id={GOOGLE_SETTINGS_ANCHOR} title={t("title")} hint={t("hint")} index={index}>
      <ConnectionBody google={google} />
    </SettingsSection>
  );
}
