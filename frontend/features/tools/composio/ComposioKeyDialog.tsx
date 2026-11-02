"use client";
import { useId, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogTrigger,
  DialogFooter,
} from "@/components/ui/Dialog";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Label } from "@/components/ui/Label";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { fieldErrors } from "../format";
import { putComposioKey } from "./api";
import { validComposioKey } from "./validation";
export function ComposioKeyDialog({ orgId, hasKey }: { orgId: string; hasKey: boolean }) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale,
    notify = useNotify(),
    router = useRouter(),
    id = useId();
  const [open, setOpen] = useState(false),
    [value, setValue] = useState(""),
    [pending, setPending] = useState(false),
    [invalid, setInvalid] = useState(false);
  function close(next: boolean) {
    if (pending) return;
    setOpen(next);
    setValue("");
    setInvalid(false);
  }
  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (pending) return;
    if (!validComposioKey(value)) {
      setInvalid(true);
      return;
    }
    setPending(true);
    try {
      await putComposioKey(orgId, { value }, locale);
      setOpen(false);
      notify.success(t("keySaved"));
      router.refresh();
    } catch (error) {
      setInvalid(fieldErrors(error).length > 0);
      notify.error(error);
    } finally {
      setValue("");
      setPending(false);
    }
  }
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <Button variant="outline">{t(hasKey ? "replaceKey" : "addKey")}</Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85dvh] overflow-y-auto">
        <DialogTitle>{t(hasKey ? "replaceKey" : "addKey")}</DialogTitle>
        <DialogDescription>{t("keyHint")}</DialogDescription>
        <form onSubmit={(event) => void submit(event)} className="grid gap-4">
          <Label htmlFor={id}>{t("apiKey")}</Label>
          <Input
            id={id}
            type="password"
            autoComplete="new-password"
            value={value}
            aria-invalid={invalid}
            aria-describedby={invalid ? id + "-error" : undefined}
            onChange={(event) => setValue(event.target.value)}
          />
          {invalid && (
            <p role="alert" id={id + "-error"} className="text-destructive text-sm">
              {t("invalidKey")}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={() => close(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" pending={pending}>
              {t("saveKey")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
