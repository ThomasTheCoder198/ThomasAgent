"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { Field } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { useNotify } from "@/lib/useNotify";

import { inviteMember, updateMemberPermissions } from "./api";
import type { Member } from "./contract";
import { normalizeEmail } from "./contract";
import { problemsFromError, validateInvite, type InviteProblems } from "./form";
import { PermissionMatrix } from "./PermissionMatrix";
import { toPermissions, type Chosen, type Held } from "./matrix";
import type { PermissionCode } from "@/lib/permissions/catalog.gen";

type Props = {
  orgId: string;
  /** Set to edit that member's permissions; otherwise the dialog invites. */
  member?: Member;
  /** The actor's own set; null for the platform admin. */
  held: Held;
  onOpenChange: (open: boolean) => void;
  /** The row core returned, so the list can refresh. */
  onSaved: (member: Member) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
};

const initialChosen = (member: Member | undefined): Chosen =>
  new Set((member?.permissions ?? []) as PermissionCode[]);

function useMemberForm({ orgId, member, onOpenChange, onSaved }: Props) {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [email, setEmail] = useState(member?.email ?? "");
  const [chosen, setChosen] = useState<Chosen>(() => initialChosen(member));
  const [problems, setProblems] = useState<InviteProblems>({});
  const [saving, setSaving] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    const permissions = toPermissions(chosen);
    const found = member ? {} : validateInvite(email, permissions.length);
    setProblems(found);
    if (Object.keys(found).length > 0) return;
    setSaving(true);
    try {
      const saved = member
        ? await updateMemberPermissions(orgId, member.id, permissions, locale)
        : await inviteMember(orgId, normalizeEmail(email), permissions, locale);
      notify.success(member ? t("permissionsSaved") : t("invited", { email: saved.email }));
      onSaved(saved);
      onOpenChange(false);
    } catch (err) {
      const fromCore = problemsFromError(err);
      if (Object.keys(fromCore).length > 0) setProblems(fromCore);
      else notify.error(err);
    } finally {
      setSaving(false);
    }
  }

  return { email, setEmail, chosen, setChosen, problems, saving, submit };
}

/** Invites (email, preset, matrix) or edits the permissions of one member; core normalizes and stays the authority. */
export function MemberDialog(props: Props) {
  const { member, held, onOpenChange, returnFocusRef } = props;
  const t = useTranslations("members");
  const common = useTranslations("common");
  const form = useMemberForm(props);
  const emailError = form.problems.email && t(`emailProblem.${form.problems.email}`);
  const permissionsError = form.problems.permissions && t("permissionsRequired");
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="max-w-3xl" returnFocusRef={returnFocusRef}>
        <DialogHeading
          title={member ? t("editTitle") : t("inviteTitle")}
          description={member ? member.email : t("inviteBody")}
        />
        <form method="post" onSubmit={(e) => void form.submit(e)} noValidate className="flex flex-col gap-4">
          <fieldset disabled={form.saving} className="flex min-w-0 flex-col gap-4">
            {!member && (
              <Field label={t("email")} required error={emailError || undefined}>
                {(control) => (
                  <Input
                    {...control}
                    type="email"
                    autoComplete="off"
                    inputMode="email"
                    placeholder={t("emailPlaceholder")}
                    value={form.email}
                    onChange={(e) => form.setEmail(e.target.value)}
                  />
                )}
              </Field>
            )}
            <div
              className={cn(
                "max-h-[50dvh] overflow-y-auto pr-1",
                permissionsError && "ring-destructive rounded-sm ring-1",
              )}
            >
              <PermissionMatrix
                value={form.chosen}
                onChange={form.setChosen}
                held={held}
                disabled={form.saving}
              />
            </div>
            {permissionsError && (
              <p role="alert" className="text-destructive text-caption font-medium">
                {permissionsError}
              </p>
            )}
          </fieldset>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="ghost">
                {common("cancel")}
              </Button>
            </DialogClose>
            <Button type="submit" pending={form.saving}>
              {member ? t("save") : t("sendInvite")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
