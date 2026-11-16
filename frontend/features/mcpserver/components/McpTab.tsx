"use client";

import { useTranslations } from "next-intl";
import { useRef, useState, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { McpKey, McpKeyCreated } from "@/lib/core/types";

import { MCP_FALLBACK_SLUG } from "../contract";
import { slugOf } from "../draft";
import { useMcpKeys, type McpKeysState } from "../useMcpKeys";
import { AddressSection } from "./AddressSection";
import { ConnectSection } from "./ConnectSection";
import { KeyDialog } from "./KeyDialog";
import { KeyRevealDialog } from "./KeyRevealDialog";
import { KeysSection } from "./KeysSection";
import { OutsideFactsSection } from "./OutsideFactsSection";
import { RevokeKeyDialog } from "./RevokeKeyDialog";

type Props = {
  orgId: string;
  agentId: string;
  /** The Agent's name; it names the server in the Claude Code command. */
  agentName: string;
};

type Dialog = { kind: "create" } | { kind: "edit"; key: McpKey } | { kind: "revoke"; key: McpKey };

function LoadFailed({
  message,
  requestId,
  onRetry,
}: {
  message: string;
  requestId?: string;
  onRetry: () => void;
}) {
  const t = useTranslations("mcpServer");
  const common = useTranslations("common");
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
        <Button variant="outline" className="self-start" onClick={onRetry}>
          {common("retry")}
        </Button>
      </div>
    </SettingsSection>
  );
}

type DialogsProps = Props & {
  dialog: Dialog | null;
  created: McpKeyCreated | null;
  slug: string;
  returnFocus: RefObject<HTMLElement | null>;
  keys: ReturnType<typeof useMcpKeys>;
  onClose: () => void;
  onCreated: (created: McpKeyCreated) => void;
  onRevealed: () => void;
};

/** Whichever dialog is open: the key form, the revoke confirm, or the one-time reveal. */
function Dialogs({ orgId, agentId, dialog, created, slug, returnFocus, keys, ...handlers }: DialogsProps) {
  return (
    <>
      {(dialog?.kind === "create" || dialog?.kind === "edit") && (
        <KeyDialog
          orgId={orgId}
          agentId={agentId}
          editing={dialog.kind === "edit" ? dialog.key : undefined}
          returnFocusRef={returnFocus}
          onClose={handlers.onClose}
          onCreated={(next) => {
            keys.added(next.key);
            handlers.onCreated(next);
          }}
          onUpdated={keys.changed}
        />
      )}
      {dialog?.kind === "revoke" && (
        <RevokeKeyDialog
          orgId={orgId}
          agentId={agentId}
          mcpKey={dialog.key}
          returnFocusRef={returnFocus}
          onClose={handlers.onClose}
          onRevoked={keys.changed}
        />
      )}
      {created && (
        <KeyRevealDialog
          created={created}
          slug={slug}
          returnFocusRef={returnFocus}
          onDone={handlers.onRevealed}
        />
      )}
    </>
  );
}

type RowsProps = {
  state: Exclude<McpKeysState, { status: "failed" }>;
  slug: string;
  show: (dialog: Dialog, opener: RefObject<HTMLElement | null>) => void;
};

/** The four settings rows; the address and command wait for the first load. */
function Rows({ state, slug, show }: RowsProps) {
  const ready = state.status === "ready" ? state.data : undefined;
  return (
    <>
      <AddressSection index={0} endpointUrl={ready?.endpointUrl} serverEnabled={ready?.serverEnabled} />
      <KeysSection
        index={1}
        state={state}
        onCreate={(opener) => show({ kind: "create" }, opener)}
        onEdit={(key, opener) => show({ kind: "edit", key }, opener)}
        onRevoke={(key, opener) => show({ kind: "revoke", key }, opener)}
      />
      <ConnectSection index={2} slug={slug} endpointUrl={ready?.endpointUrl} />
      <OutsideFactsSection index={3} />
    </>
  );
}

/** The Agent's "MCP server" tab: its address, its access keys, the Claude Code command and what callers get. */
export function McpTab({ orgId, agentId, agentName }: Props) {
  const t = useTranslations("mcpServer");
  const keys = useMcpKeys(orgId, agentId);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [created, setCreated] = useState<McpKeyCreated | null>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const slug = slugOf(agentName, MCP_FALLBACK_SLUG);
  /** Opens a dialog and remembers the control that opened it, where focus returns on close. */
  const show = (next: Dialog, opener: RefObject<HTMLElement | null>) => {
    returnFocus.current = opener.current;
    setDialog(next);
  };
  const { state } = keys;

  return (
    <div>
      <p className="text-muted-foreground max-w-2xl pb-6 text-sm leading-relaxed">{t("intro")}</p>
      {state.status === "failed" ? (
        <LoadFailed message={state.message} requestId={state.requestId} onRetry={keys.reload} />
      ) : (
        <Rows state={state} slug={slug} show={show} />
      )}
      <Dialogs
        orgId={orgId}
        agentId={agentId}
        agentName={agentName}
        dialog={dialog}
        created={created}
        slug={slug}
        returnFocus={returnFocus}
        keys={keys}
        onClose={() => setDialog(null)}
        onCreated={setCreated}
        onRevealed={() => setCreated(null)}
      />
    </div>
  );
}
