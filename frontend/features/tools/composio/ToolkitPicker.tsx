"use client";
import { useId, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { RequiredLegend } from "@/components/ui/Field";
import { Label } from "@/components/ui/Label";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { updateComposio } from "./api";
import { COMPOSIO_MAX_TOOLKITS, COMPOSIO_TOOLKIT_PATTERN } from "./validation";
export function ToolkitPicker({ orgId, toolkits }: { orgId: string; toolkits: string[] }) {
  const t = useTranslations("composio"),
    common = useTranslations("common"),
    locale = useLocale() as Locale,
    notify = useNotify(),
    router = useRouter(),
    id = useId();
  const [draft, setDraft] = useState(""),
    [pending, setPending] = useState(false),
    [invalid, setInvalid] = useState(false);
  async function save(next: string[]) {
    if (pending) return;
    setPending(true);
    setInvalid(false);
    try {
      await updateComposio(orgId, { toolkits: next }, locale);
      setDraft("");
      notify.success(t("toolkitsSaved"));
      router.refresh();
    } catch (error) {
      setInvalid(true);
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  function add(event: React.FormEvent) {
    event.preventDefault();
    if (
      !COMPOSIO_TOOLKIT_PATTERN.test(draft) ||
      toolkits.includes(draft) ||
      toolkits.length >= COMPOSIO_MAX_TOOLKITS
    ) {
      setInvalid(true);
      return;
    }
    void save([...toolkits, draft]);
  }
  return (
    <div className="grid min-w-0 gap-4">
      <div>
        <h3 className="font-semibold">{t("toolkits")}</h3>
        <p id={id + "-hint"} className="text-muted-foreground text-sm">
          {t("toolkitHint")}
        </p>
      </div>
      {toolkits.length > 0 && (
        <ul className="flex flex-wrap gap-2">
          {toolkits.map((toolkit) => (
            <li key={toolkit}>
              <Button
                variant="secondary"
                className="h-auto min-h-11 max-w-full rounded-full break-all whitespace-normal"
                disabled={pending}
                aria-label={t("removeToolkit", { toolkit })}
                onClick={() => void save(toolkits.filter((value) => value !== toolkit))}
              >
                {toolkit}
                <span aria-hidden="true">×</span>
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={add} className="grid gap-2">
        <Label htmlFor={id} required>
          {t("toolkitSlug")}
        </Label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id={id}
            className="min-w-0 flex-1"
            aria-required
            placeholder={t("toolkitSlugPlaceholder")}
            value={draft}
            disabled={pending}
            aria-invalid={invalid}
            aria-describedby={id + (invalid ? "-error" : "-hint")}
            onChange={(event) => setDraft(event.target.value)}
          />
          <Button type="submit" variant="outline" pending={pending}>
            {t("addToolkit")}
          </Button>
        </div>
        <RequiredLegend>{common("requiredLegend")}</RequiredLegend>
        {invalid && (
          <p id={id + "-error"} role="alert" className="text-destructive text-sm">
            {t("invalidToolkit")}
          </p>
        )}
      </form>
    </div>
  );
}
