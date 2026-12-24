"use client";
import { useId } from "react";
import { useTranslations } from "next-intl";
import { Input } from "@/components/ui/Input";
import { Label } from "@/components/ui/Label";
import { Select, SelectTrigger, SelectValue, SelectContent, SelectItem } from "@/components/ui/Select";
import type { FieldError } from "@/lib/api/field-errors";
import type { MCPServerCreate } from "./types";
import { MCP_SLUG_MAX } from "./validation";
type Props = {
  errorId: string;
  input: MCPServerCreate;
  fields: FieldError[];
  change: (patch: Partial<MCPServerCreate>) => void;
};
export function McpServerFields({ input, fields, change, errorId }: Props) {
  const t = useTranslations("mcp"),
    id = useId();
  return (
    <>
      {(["name", "slug", "url"] as const).map((field) => (
        <div key={field} className="grid gap-2">
          <Label htmlFor={id + field} required>
            {t(field)}
          </Label>
          <Input
            id={id + field}
            value={input[field]}
            aria-required
            placeholder={t(`placeholder.${field}`)}
            maxLength={field === "slug" ? MCP_SLUG_MAX : undefined}
            aria-invalid={fields.some((error) => error.field === field)}
            aria-describedby={fields.length ? errorId : undefined}
            onChange={(event) => change({ [field]: event.target.value })}
          />
        </div>
      ))}
      <div className="grid gap-2">
        <Label htmlFor={id + "-transport"}>{t("transportLabel")}</Label>
        <Select
          value={input.transport}
          onValueChange={(transport) => change({ transport: transport as MCPServerCreate["transport"] })}
        >
          <SelectTrigger id={id + "-transport"}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(["streamable_http", "sse"] as const).map((value) => (
              <SelectItem key={value} value={value}>
                {t("transport." + value)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="grid gap-2">
        <Label htmlFor={id + "-auth"}>{t("authLabel")}</Label>
        <Select
          value={input.authKind}
          onValueChange={(authKind) => change({ authKind: authKind as MCPServerCreate["authKind"] })}
        >
          <SelectTrigger id={id + "-auth"}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(["none", "header", "oauth"] as const).map((value) => (
              <SelectItem key={value} value={value}>
                {t("auth." + value)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {input.authKind === "header" && (
        <div className="grid gap-2">
          <Label htmlFor={id + "-header"} required>
            {t("headerName")}
          </Label>
          <Input
            id={id + "-header"}
            aria-required
            placeholder={t("placeholder.headerName")}
            value={input.headerName ?? ""}
            aria-invalid={fields.some((error) => error.field === "headerName")}
            onChange={(event) => change({ headerName: event.target.value })}
          />
        </div>
      )}
    </>
  );
}
