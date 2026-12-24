"use client";
import type { FieldError } from "@/lib/api/field-errors";
import { useTranslations } from "next-intl";
import { useEffect, useRef } from "react";
import { fieldMessage } from "../format";
export function McpFieldErrors({ fields, id }: { fields: FieldError[]; id?: string }) {
  const t = useTranslations("tools");
  const summary = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (fields.length) summary.current?.focus();
  }, [fields]);
  return fields.length ? (
    <div role="alert" id={id} tabIndex={-1} ref={summary} className="text-destructive text-sm">
      {fields.map((field, index) => (
        <p key={index}>
          <code>{field.field}</code> — {t(`fields.${fieldMessage(field.code)}`)}
        </p>
      ))}
    </div>
  ) : null;
}
