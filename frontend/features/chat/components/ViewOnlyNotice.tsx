"use client";

import { useTranslations } from "next-intl";

import type { ViewOnly } from "../view-only";

/** Stands where the composer would be: the viewer reads this conversation but only its creator can write to it. */
export function ViewOnlyNotice({ viewOnly }: { viewOnly: ViewOnly }) {
  const t = useTranslations("chat");
  return (
    <p
      role="status"
      className="border-divider text-muted-foreground rounded-lg border px-4 py-3 text-sm leading-snug break-words"
    >
      {viewOnlyText(viewOnly, t)}
    </p>
  );
}

function viewOnlyText(viewOnly: ViewOnly, t: ReturnType<typeof useTranslations<"chat">>): string {
  if (viewOnly.kind === "member") return t("viewOnly", { name: viewOnly.name });
  if (viewOnly.kind === "widget") return t("viewOnlyWidget");
  if (viewOnly.kind === "mcp") return t("viewOnlyMcp");
  return t("viewOnlyUnknown");
}
