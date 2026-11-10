"use client";
import { useRef, useState, type FormEvent } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import { Checkbox } from "@/components/ui/Checkbox";
import { Dialog, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { Field, RequiredLegend } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { Textarea } from "@/components/ui/Textarea";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { useNotify } from "@/lib/useNotify";
import { uploadApp } from "../api";
import { APP_CONTRACT_URL, MANIFEST_MAX_BYTES } from "../contract";
import { fieldErrors, fieldMessage } from "../format";
type Props = { orgId: string; onOpenChange: (open: boolean) => void; upload?: typeof uploadApp };
function useUploadDraft({ orgId, onOpenChange, upload = uploadApp }: Props) {
  const t = useTranslations("tools"),
    common = useTranslations("common"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [manifest, setManifest] = useState(""),
    [activate, setActivate] = useState(false),
    [pending, setPending] = useState(false);
  const [problem, setProblem] = useState<string>(),
    [fields, setFields] = useState<ReturnType<typeof fieldErrors>>([]);
  const textarea = useRef<HTMLTextAreaElement>(null),
    summary = useRef<HTMLDivElement>(null);
  async function read(file?: File) {
    if (!file) return;
    if (!/\.ya?ml$/i.test(file.name)) {
      setProblem(t("fileType"));
      return;
    }
    if (file.size > MANIFEST_MAX_BYTES) {
      setProblem(t("tooLarge"));
      return;
    }
    try {
      const text = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result));
        reader.onerror = reject;
        reader.readAsText(file);
      });
      setManifest(text);
      setProblem(undefined);
      setFields([]);
    } catch {
      setProblem(t("readFailed"));
    }
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const error = !manifest.trim()
      ? t("emptyManifest")
      : new TextEncoder().encode(manifest).length > MANIFEST_MAX_BYTES
        ? t("tooLarge")
        : undefined;
    setProblem(error);
    setFields([]);
    if (error) {
      textarea.current?.focus();
      return;
    }
    setPending(true);
    try {
      await upload(orgId, { manifest, activate }, locale);
      notify.success(t("uploaded"));
      onOpenChange(false);
      router.refresh();
    } catch (error) {
      setFields(fieldErrors(error));
      if (error instanceof ApiError && error.code === "APP_VERSION_EXISTS") setProblem(t("versionConflict"));
      notify.error(error);
      requestAnimationFrame(() => summary.current?.focus());
    } finally {
      setPending(false);
    }
  }
  return {
    t,
    common,
    manifest,
    setManifest,
    activate,
    setActivate,
    pending,
    problem,
    setProblem,
    fields,
    setFields,
    textarea,
    summary,
    read,
    submit,
  };
}
export function UploadAppDialog(props: Props) {
  const { onOpenChange } = props;
  const {
    t,
    common,
    manifest,
    setManifest,
    activate,
    setActivate,
    pending,
    problem,
    setProblem,
    fields,
    setFields,
    textarea,
    summary,
    read,
    submit,
  } = useUploadDraft(props);
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!pending) onOpenChange(open);
      }}
    >
      <DialogContent className="max-w-xl overflow-y-auto">
        <DialogHeading title={t("uploadManifest")} description={t("uploadBody")} />
        <a href={APP_CONTRACT_URL} target="_blank" rel="noreferrer" className="text-link underline">
          {t("contract")}
        </a>
        <form onSubmit={(event) => void submit(event)} className="flex flex-col gap-4" noValidate>
          <Field label={t("manifest")} required error={problem}>
            {(control) => (
              <Textarea
                {...control}
                ref={textarea}
                rows={8}
                value={manifest}
                disabled={pending}
                onChange={(event) => {
                  setManifest(event.target.value);
                  setProblem(undefined);
                  setFields([]);
                }}
                className="font-mono text-sm"
              />
            )}
          </Field>
          <Field label={t("chooseFile")}>
            {(control) => (
              <Input
                {...control}
                type="file"
                accept=".yaml,.yml"
                disabled={pending}
                onChange={(event) => void read(event.target.files?.[0])}
              />
            )}
          </Field>
          <label className="flex min-h-11 items-center gap-3">
            <Checkbox
              checked={activate}
              disabled={pending}
              onCheckedChange={(value) => setActivate(value === true)}
            />
            {t("activateUpload")}
          </label>
          <p className="text-muted-foreground text-sm">{t("activateHint")}</p>
          <div
            ref={summary}
            tabIndex={-1}
            role={fields.length ? "alert" : undefined}
            className="break-words outline-none"
          >
            {fields.map((field, index) => (
              <p key={index} className="text-destructive text-sm">
                <code className="font-mono">{field.field}</code>
                {" — "}
                <span>{t(`fields.${fieldMessage(field.code)}`)}</span>
              </p>
            ))}
          </div>
          <RequiredLegend>{common("requiredLegend")}</RequiredLegend>
          <DialogFooter>
            <Button variant="ghost" type="button" disabled={pending} onClick={() => onOpenChange(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" pending={pending} aria-busy={pending}>
              {t("upload")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
export function UploadAppButton({ orgId }: { orgId: string }) {
  const t = useTranslations("tools"),
    [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>{t("uploadManifest")}</Button>
      {open && <UploadAppDialog orgId={orgId} onOpenChange={setOpen} />}
    </>
  );
}
