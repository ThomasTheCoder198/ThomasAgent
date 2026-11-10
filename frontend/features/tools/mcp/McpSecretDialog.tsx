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
import { RequiredLegend } from "@/components/ui/Field";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { fieldErrors } from "../format";
import { putMcpSecret } from "./api";
import type { MCPServer } from "./types";
import { MCP_SECRET_MAX_BYTES } from "./validation";
import { McpFieldErrors } from "./McpFieldErrors";
export function McpSecretDialog({ orgId, server }: { orgId: string; server: MCPServer }) {
  const t = useTranslations("mcp"),
    common = useTranslations("common"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify(),
    id = useId();
  const [open, setOpen] = useState(false),
    [value, setValue] = useState(""),
    [pending, setPending] = useState(false),
    [fields, setFields] = useState<{ field: string; code: string }[]>([]);
  function close(next: boolean) {
    if (!pending) {
      setOpen(next);
      setValue("");
      setFields([]);
    }
  }
  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (pending) return;
    if (
      !value.trim() ||
      new TextEncoder().encode(value).length > MCP_SECRET_MAX_BYTES ||
      [...value].some((character) => character !== "\t" && (character < " " || character === "\u007f"))
    ) {
      setFields([{ field: "value", code: "INVALID" }]);
      return;
    }
    setPending(true);
    try {
      await putMcpSecret(orgId, server.id, { value }, locale);
      setValue("");
      setOpen(false);
      notify.success(t("secretSaved"));
      router.refresh();
    } catch (error) {
      setFields(fieldErrors(error));
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <Button variant="outline">{t(server.hasSecret ? "replaceSecret" : "setSecret")}</Button>
      </DialogTrigger>
      <DialogContent className="max-h-(--layer-height) overflow-y-auto">
        <DialogTitle>{t(server.hasSecret ? "replaceSecret" : "setSecret")}</DialogTitle>
        <DialogDescription>{t("secretHint")}</DialogDescription>
        <form onSubmit={(event) => void submit(event)} className="grid gap-4">
          <Label htmlFor={id} required>
            {t("headerValue")}
          </Label>
          <Input
            id={id}
            aria-required
            type="password"
            autoComplete="new-password"
            value={value}
            aria-invalid={fields.length > 0}
            aria-describedby={fields.length ? id + "-errors" : undefined}
            onChange={(event) => setValue(event.target.value)}
          />
          <McpFieldErrors fields={fields} id={id + "-errors"} />
          <RequiredLegend>{common("requiredLegend")}</RequiredLegend>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={() => close(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" pending={pending}>
              {t("saveSecret")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
