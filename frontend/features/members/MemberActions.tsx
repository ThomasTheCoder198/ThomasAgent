"use client";

import { MoreHorizontal } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useRef, useState, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/DropdownMenu";
import { ConfirmDelete } from "@/features/knowledge-bases/components/ConfirmDelete";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";

import { removeMember, resendInvite } from "./api";
import { loginLink, type Member } from "./contract";
import { MemberDialog } from "./MemberDialog";
import type { Held } from "./matrix";
import type { RowAction } from "./row-actions";

type Props = {
  orgId: string;
  member: Member;
  actions: RowAction[];
  held: Held;
  /** The row changed on the server: reload the page on screen. */
  onChanged: () => void;
};

/** Resend, then say what happened to the email: with no SMTP the invitation is renewed but nothing was sent. */
function useResend(orgId: string, member: Member, onChanged: () => void) {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [busy, setBusy] = useState(false);
  async function resend() {
    setBusy(true);
    try {
      const renewed = await resendInvite(orgId, member.id, locale);
      notify.success(
        renewed.emailStatus === "not_configured" ? t("resentNoMail") : t("resent", { email: member.email }),
      );
      onChanged();
    } catch (err) {
      notify.error(err);
    } finally {
      setBusy(false);
    }
  }
  return { busy, resend };
}

function useCopyLink() {
  const t = useTranslations("members");
  const notify = useNotify();
  return async () => {
    try {
      await navigator.clipboard.writeText(loginLink(window.location.origin));
      notify.success(t("linkCopied"));
    } catch {
      notify.problem(t("linkCopyFailed"));
    }
  };
}

type MenuProps = {
  email: string;
  actions: RowAction[];
  pending: boolean;
  busy: boolean;
  trigger: RefObject<HTMLButtonElement | null>;
  on: Record<RowAction, () => void>;
};

/** The menu itself: only the actions this row offers, the destructive one last behind a separator. */
function RowMenu({ email, actions, pending, busy, trigger, on }: MenuProps) {
  const t = useTranslations("members");
  const labels: Record<Exclude<RowAction, "remove">, string> = {
    edit: t("editPermissions"),
    resend: t("resend"),
    copyLink: t("copyLink"),
  };
  const plain = actions.filter((action): action is Exclude<RowAction, "remove"> => action !== "remove");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          ref={trigger}
          variant="ghost"
          size="icon-sm"
          pending={busy}
          aria-label={t("rowActions", { email })}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {plain.map((action) => (
          <DropdownMenuItem key={action} onSelect={on[action]}>
            {labels[action]}
          </DropdownMenuItem>
        ))}
        {actions.includes("remove") && (
          <>
            {plain.length > 0 && <DropdownMenuSeparator />}
            <DropdownMenuItem variant="destructive" onSelect={on.remove}>
              {pending ? t("cancelInvite") : t("remove")}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

type RemoveProps = {
  orgId: string;
  member: Member;
  trigger: RefObject<HTMLButtonElement | null>;
  onOpenChange: (open: boolean) => void;
  onChanged: () => void;
};

/** Removing asks first; a cancelled invitation and a removed member read differently. */
function RemoveConfirm({ orgId, member, trigger, onOpenChange, onChanged }: RemoveProps) {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  const pending = member.status !== "active";
  return (
    <ConfirmDelete
      onOpenChange={onOpenChange}
      returnFocusRef={trigger}
      title={t(pending ? "cancelInviteTitle" : "removeTitle", { email: member.email })}
      body={t(pending ? "cancelInviteBody" : "removeBody")}
      successMessage={t(pending ? "inviteCancelled" : "removed", { email: member.email })}
      confirmLabel={pending ? t("cancelInvite") : t("remove")}
      cancelLabel={t("keep")}
      onConfirm={async () => {
        await removeMember(orgId, member.id, locale);
        onChanged();
      }}
    />
  );
}

/** The row's menu with the edit dialog and the removal confirmation it opens. */
export function MemberActions({ orgId, member, actions, held, onChanged }: Props) {
  const trigger = useRef<HTMLButtonElement>(null);
  const [editing, setEditing] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const { busy, resend } = useResend(orgId, member, onChanged);
  const copyLink = useCopyLink();
  if (actions.length === 0) return null;
  const on = {
    edit: () => setEditing(true),
    resend: () => void resend(),
    copyLink: () => void copyLink(),
    remove: () => setConfirming(true),
  };
  return (
    <>
      <RowMenu
        email={member.email}
        actions={actions}
        pending={member.status !== "active"}
        busy={busy}
        trigger={trigger}
        on={on}
      />
      {editing && (
        <MemberDialog
          orgId={orgId}
          member={member}
          held={held}
          returnFocusRef={trigger}
          onOpenChange={setEditing}
          onSaved={onChanged}
        />
      )}
      {confirming && (
        <RemoveConfirm
          orgId={orgId}
          member={member}
          trigger={trigger}
          onOpenChange={setConfirming}
          onChanged={onChanged}
        />
      )}
    </>
  );
}
