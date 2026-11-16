"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent, type RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogHeading } from "@/components/ui/Dialog";
import { Field, SwitchField } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { createOrganization, retryOrganization, updateOrganization } from "./api";
import { orgHome, validateOrgName, type Organization, type OrgNameProblem } from "./contract";
import { DeleteOrgDialog } from "./DeleteOrgDialog";
import { OrgStatusDot } from "./OrgStatusDot";

type DialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
};
type Props = ({ mode: "create" } & DialogProps) | ({ mode: "edit"; org: Organization } & DialogProps);

const NAME_PROBLEM_KEY: Record<OrgNameProblem, "nameRequired" | "nameTooLong" | "nameInvalid"> = {
  required: "nameRequired",
  tooLong: "nameTooLong",
  invalid: "nameInvalid",
};

function takenName(err: unknown): boolean {
  const fields =
    err instanceof ApiError
      ? (err.details?.fields as { field: string; code: string }[] | undefined)
      : undefined;
  return (
    err instanceof ApiError && err.code === ErrorCode.CONFLICT && !!fields?.some((f) => f.field === "name")
  );
}

/**
 * Core answers 200 even when ragx did not come up, so an org that is not ready and synced gets a problem toast.
 * The error code is not repeated there: the dialog's status line and the org's station already show it.
 */
function useProvisionProblem() {
  const t = useTranslations("orgs");
  const notify = useNotify();
  return (org: Organization): boolean => {
    if (org.ragxStatus === "ready" && org.settingsSynced) return false;
    notify.problem(t("errors.notReady"));
    return true;
  };
}

const isSettled = (org: Organization) => org.ragxStatus === "ready" && org.settingsSynced;

/** Retry provisioning; `shown` is core's answer at once, and the refresh brings the same state to the sidebar. */
function useProvisionRetry(org: Organization | null) {
  const t = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const reportProblem = useProvisionProblem();
  const [retried, setRetried] = useState<Organization>();
  const [pending, setPending] = useState(false);

  async function retry() {
    if (!org) return;
    setPending(true);
    try {
      const next = await retryOrganization(org.id, locale);
      setRetried(next);
      // A retry that comes back not ready did not do its job: no "done" toast.
      if (!reportProblem(next)) notify.success(t("retried"));
      router.refresh();
    } catch (err) {
      notify.error(err);
    } finally {
      setPending(false);
    }
  }

  const shown = retried ?? org;
  // A ready, synced org has nothing to act on; the status line only appears when provisioning needs a look.
  const visible = shown !== null && (retried !== undefined || !isSettled(shown));
  return { shown: visible ? shown : null, retry, pending };
}

type Draft = { name: string; externalParsing: boolean };

/** Validate, save and navigate; the name error stays in the field, every other outcome is a toast. */
function useOrgSave(editing: Organization | null, onSaved: () => void) {
  const t = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const reportProblem = useProvisionProblem();
  const [nameError, setNameError] = useState<string>();
  const [saving, setSaving] = useState(false);

  async function save({ name, externalParsing }: Draft) {
    const problem = validateOrgName(name);
    setNameError(problem ? t(`errors.${NAME_PROBLEM_KEY[problem]}`) : undefined);
    if (problem) return;
    setSaving(true);
    try {
      const input = { name: name.trim(), externalParsing };
      const saved = editing
        ? await updateOrganization(editing.id, input, locale)
        : await createOrganization(input, locale);
      // The save itself succeeded either way; a not-ready org adds its own problem toast after the confirmation.
      notify.success(editing ? t("saved") : t("created"));
      reportProblem(saved);
      onSaved();
      if (!editing) router.push(orgHome(saved.id));
      // The shell layout stays mounted across the navigation, so its org list and plate need a server refresh either way.
      router.refresh();
    } catch (err) {
      if (takenName(err)) setNameError(t("errors.nameTaken"));
      else notify.error(err);
    } finally {
      setSaving(false);
    }
  }

  return { save, nameError, saving };
}

const editingOf = (props: Props) => (props.mode === "edit" ? props.org : null);

/** An edit counts only when it would change the saved org, so an unchanged form never sends a PATCH. */
const changesOrg = (editing: Organization | null, { name, externalParsing }: Draft) =>
  !editing || name.trim() !== editing.name || externalParsing !== editing.externalParsing;

function useOrgCopy(editing: Organization | null) {
  const t = useTranslations("orgs");
  const common = useTranslations("common");
  return editing
    ? { title: t("settingsTitle"), description: undefined, submit: common("save") }
    : { title: t("createTitle"), description: t("createBody"), submit: t("create") };
}

export function OrgDialog(props: Props) {
  const t = useTranslations("orgs");
  const editing = editingOf(props);
  const copy = useOrgCopy(editing);
  const [name, setName] = useState(editing?.name ?? "");
  const [externalParsing, setExternalParsing] = useState(editing?.externalParsing ?? true);
  const saving = useOrgSave(editing, () => props.onOpenChange(false));
  const retrying = useProvisionRetry(editing);
  const pending = saving.saving || retrying.pending;
  const deleting = editing?.ragxStatus === "deleting";
  const dirty = !deleting && changesOrg(editing, { name, externalParsing });

  function submit(event: FormEvent) {
    event.preventDefault();
    if (dirty) void saving.save({ name, externalParsing });
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent returnFocusRef={props.returnFocusRef}>
        <DialogHeading title={copy.title} description={copy.description} />
        <form onSubmit={submit} noValidate className="flex flex-col gap-6">
          <Field label={t("name")} required error={saving.nameError}>
            {(control) => (
              <Input
                {...control}
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoComplete="off"
                placeholder={t("namePlaceholder")}
                required
                disabled={deleting}
              />
            )}
          </Field>
          <SwitchField
            label={t("externalParsing")}
            hint={t("externalParsingHint")}
            checked={externalParsing}
            onCheckedChange={setExternalParsing}
            disabled={deleting}
          />
          {retrying.shown && (
            <ProvisioningState org={retrying.shown} pending={pending} onRetry={retrying.retry} />
          )}
          <FormActions submitLabel={copy.submit} pending={pending} dirty={dirty} />
        </form>
        {editing && (
          <div className="border-divider mt-4 border-t pt-4">
            <DeleteOrgDialog org={editing} onAccepted={() => props.onOpenChange(false)} />
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

function FormActions({
  submitLabel,
  pending,
  dirty,
}: {
  submitLabel: string;
  pending: boolean;
  dirty: boolean;
}) {
  const common = useTranslations("common");
  return (
    <div className="flex flex-wrap justify-end gap-2">
      <DialogClose asChild>
        <Button variant="ghost">{common("cancel")}</Button>
      </DialogClose>
      <Button type="submit" pending={pending} disabled={!dirty}>
        {submitLabel}
      </Button>
    </div>
  );
}

function ProvisioningState({
  org,
  pending,
  onRetry,
}: {
  org: Organization;
  pending: boolean;
  onRetry: () => void;
}) {
  const t = useTranslations("orgs");
  // Provisioning is synchronous, so a pending org is stuck (a process died mid-call): Retry is the way out.
  const needsRetry = org.ragxStatus !== "deleting" && (org.ragxStatus !== "ready" || !org.settingsSynced);
  const statusRef = useRef<HTMLParagraphElement>(null);
  const retryClicked = useRef(false);
  // The Retry button unmounts (or is disabled) when core answers, which would drop focus to the dialog:
  // keep it on the status line, which is also the live region that announces the new state.
  useEffect(() => {
    if (retryClicked.current && !pending) {
      retryClicked.current = false;
      statusRef.current?.focus();
    }
  }, [org, pending]);
  return (
    <div className="border-divider flex flex-wrap items-center justify-between gap-3 border-t pt-4 text-sm">
      <p ref={statusRef} role="status" tabIndex={-1} className="flex flex-col gap-1 outline-none">
        <span className="text-muted-foreground text-xs">{t("provisioningLabel")}</span>
        <span className="flex items-center gap-2">
          <OrgStatusDot status={org.ragxStatus} label={t(`status.${org.ragxStatus}`)} />
          <span className="font-medium">{t(`status.${org.ragxStatus}`)}</span>
          {!org.settingsSynced && org.ragxStatus === "ready" && (
            <span className="text-muted-foreground">· {t("settingsSyncing")}</span>
          )}
        </span>
        {org.ragxErrorCode && (
          <span className="tabular text-destructive mt-0.5 block text-xs">{org.ragxErrorCode}</span>
        )}
      </p>
      {needsRetry && (
        <Button
          variant="outline"
          onClick={() => {
            retryClicked.current = true;
            onRetry();
          }}
          pending={pending}
        >
          {t("retry")}
        </Button>
      )}
    </div>
  );
}
