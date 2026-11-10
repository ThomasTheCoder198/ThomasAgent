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
import { RequiredLegend } from "@/components/ui/Field";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { fieldErrors } from "../format";
import { mcpPage } from "../contract";
import { createMcpServer } from "./api";
import type { MCPServerCreate } from "./types";
import { suggestSlug, validateMcp } from "./validation";
import { McpFieldErrors } from "./McpFieldErrors";
import { McpServerFields } from "./McpServerFields";
const EMPTY: MCPServerCreate = {
  name: "",
  slug: "",
  url: "",
  transport: "streamable_http",
  authKind: "none",
};
export function AddMcpServerDialog({ orgId }: { orgId: string }) {
  const errorId = useId();
  const t = useTranslations("mcp"),
    common = useTranslations("common"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [open, setOpen] = useState(false),
    [input, setInput] = useState(EMPTY),
    [slugEdited, setSlugEdited] = useState(false),
    [pending, setPending] = useState(false),
    [fields, setFields] = useState<{ field: string; code: string }[]>([]);
  function change(patch: Partial<MCPServerCreate>) {
    if (patch.slug !== undefined) setSlugEdited(true);
    setInput({
      ...input,
      ...patch,
      ...(patch.name !== undefined && !slugEdited ? { slug: suggestSlug(patch.name) } : {}),
    });
  }
  function close(value: boolean) {
    if (pending) return;
    setOpen(value);
    if (!value) {
      setInput(EMPTY);
      setSlugEdited(false);
      setFields([]);
    }
  }
  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (pending) return;
    const body = {
      ...input,
      name: input.name.trim(),
      url: input.url.trim(),
      headerName: input.authKind === "header" ? input.headerName?.trim() : undefined,
    };
    const invalid = validateMcp(body);
    setFields(invalid);
    if (invalid.length) return;
    setPending(true);
    try {
      const server = await createMcpServer(orgId, body, locale);
      notify.success(t("created"));
      setOpen(false);
      router.push(mcpPage(server.id));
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
        <Button>{t("add")}</Button>
      </DialogTrigger>
      <DialogContent className="max-h-(--layer-height) overflow-y-auto">
        <DialogTitle>{t("add")}</DialogTitle>
        <DialogDescription>{t("addHint")}</DialogDescription>
        <form onSubmit={(event) => void submit(event)} noValidate className="flex min-w-0 flex-col gap-4">
          <McpServerFields input={input} fields={fields} change={change} errorId={errorId} />
          <McpFieldErrors fields={fields} id={errorId} />
          <RequiredLegend>{common("requiredLegend")}</RequiredLegend>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={() => close(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" pending={pending}>
              {t("create")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
