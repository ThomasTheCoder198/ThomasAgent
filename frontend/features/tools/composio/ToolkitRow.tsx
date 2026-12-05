"use client";

import { useState } from "react";
import { useTranslations } from "next-intl";

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
} from "@/components/ui/AlertDialog";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { useCan } from "@/lib/permissions/useCan";
import { ToolkitLogo } from "./ToolkitLogo";
import type { PendingConnect } from "./useToolkitConnect";
import type { ComposioToolkit, ComposioToolkitStatus } from "./types";

type Props = {
  toolkit: ComposioToolkit;
  pending: PendingConnect | null;
  onConnect: (slug: string, requiresAuthorization: boolean, status: ComposioToolkitStatus) => void;
  onCancel: () => void;
  /** Resolves when the account is gone; rejects (after reporting) when it is not. */
  onDisconnect: (slug: string) => Promise<void>;
};

function StateBadge({ toolkit }: { toolkit: ComposioToolkit }) {
  const t = useTranslations("composio");
  if (toolkit.state === "available") return null;
  const variant = toolkit.state === "needs_reauth" ? "warning" : "success";
  return (
    <span className="flex min-w-0 items-center gap-2">
      <Badge variant={variant}>{t("state." + toolkit.state)}</Badge>
      {toolkit.accountLabel && (
        <span className="text-muted-foreground truncate text-sm" title={toolkit.accountLabel}>
          {toolkit.accountLabel}
        </span>
      )}
    </span>
  );
}

function DisconnectDialog({
  toolkit,
  open,
  onOpenChange,
  onDisconnect,
}: Pick<Props, "toolkit" | "onDisconnect"> & { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useTranslations("composio");
  const [busy, setBusy] = useState(false);
  const turnOff = toolkit.state === "enabled";
  async function confirm() {
    setBusy(true);
    try {
      await onDisconnect(toolkit.slug);
      onOpenChange(false);
    } catch {
      // Reported by the caller; the dialog stays so the user can retry.
    } finally {
      setBusy(false);
    }
  }
  return (
    <AlertDialog
      open={open}
      onOpenChange={(value) => {
        if (!busy) onOpenChange(value);
      }}
    >
      <AlertDialogContent>
        <AlertDialogTitle>
          {t(turnOff ? "turnOffTitle" : "disconnectTitle", { name: toolkit.name })}
        </AlertDialogTitle>
        <AlertDialogDescription>{t(turnOff ? "turnOffHint" : "disconnectHint")}</AlertDialogDescription>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{t("cancel")}</AlertDialogCancel>
          <Button variant="destructive" pending={busy} onClick={() => void confirm()}>
            {t(turnOff ? "turnOff" : "disconnect")}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function ConnectAction({
  toolkit,
  busy,
  onConnect,
}: Pick<Props, "toolkit" | "onConnect"> & { busy: boolean }) {
  const t = useTranslations("composio");
  const connected = toolkit.state === "connected" || toolkit.state === "enabled";
  if (connected) return null;
  const reconnect = toolkit.state === "needs_reauth";
  const label = reconnect ? "reconnect" : toolkit.authType === "none" ? "enable" : "connect";
  return (
    <Button
      // A catalog page holds twenty of these: the sticker stays the page's one primary action, so rows use outline.
      variant="outline"
      disabled={busy}
      onClick={() =>
        onConnect(toolkit.slug, toolkit.authType !== "none", {
          state: toolkit.state,
          accountLabel: toolkit.accountLabel,
        })
      }
    >
      {t(label)}
    </Button>
  );
}

function PendingAction({ pending, onCancel }: Pick<Props, "pending" | "onCancel">) {
  const t = useTranslations("composio");
  return (
    <span className="flex flex-wrap items-center gap-2">
      <span role="status" className="text-muted-foreground text-sm">
        {t("waiting")}
      </span>
      {pending?.fallbackUrl && (
        <Button asChild variant="outline">
          <a href={pending.fallbackUrl} target="_blank" rel="noopener noreferrer">
            {t("openLink")}
          </a>
        </Button>
      )}
      <Button variant="ghost" onClick={onCancel}>
        {t("cancel")}
      </Button>
    </span>
  );
}

function RowActions({ toolkit, pending, onConnect, onCancel, onDisconnect }: Props) {
  const t = useTranslations("composio");
  const [confirming, setConfirming] = useState(false);
  // Connect and enable change the org's tools (`tools.update`), disconnect removes them (`tools.delete`).
  const canConnect = useCan("tools.update");
  const canDisconnect = useCan("tools.delete");
  if (pending?.slug === toolkit.slug) return <PendingAction pending={pending} onCancel={onCancel} />;
  const busy = pending !== null;
  return (
    <span className="flex flex-wrap items-center gap-2">
      {canConnect && <ConnectAction toolkit={toolkit} busy={busy} onConnect={onConnect} />}
      {canDisconnect && toolkit.state !== "available" && (
        <Button variant="outline" disabled={busy} onClick={() => setConfirming(true)}>
          {t(toolkit.state === "enabled" ? "turnOff" : "disconnect")}
        </Button>
      )}
      <DisconnectDialog
        toolkit={toolkit}
        open={confirming}
        onOpenChange={setConfirming}
        onDisconnect={onDisconnect}
      />
    </span>
  );
}

/**
 * One toolkit: logo, name with a line of what it does, the state, and the one action that fits the state. Flat ruled
 * row (the list draws the rules); on a phone the action drops under the text.
 */
export function ToolkitRow(props: Props) {
  const t = useTranslations("composio");
  const { toolkit } = props;
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-3 py-3">
      <div className="flex min-w-0 flex-1 basis-48 items-start gap-3">
        {/* The logo sits on the name line, a glyph beside the name rather than a tile beside the whole entry. */}
        <ToolkitLogo name={toolkit.name} url={toolkit.logoUrl} />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
            <span className="truncate font-semibold" title={toolkit.name}>
              {toolkit.name}
            </span>
            <span className="text-muted-foreground text-xs">{t("auth." + toolkit.authType)}</span>
          </div>
          {toolkit.description && (
            <p className="text-muted-foreground truncate text-sm" title={toolkit.description}>
              {toolkit.description}
            </p>
          )}
          <div className="mt-1 empty:hidden">
            <StateBadge toolkit={toolkit} />
          </div>
        </div>
      </div>
      <RowActions {...props} />
    </li>
  );
}
