import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";

import type { RagxStatus } from "./contract";

/** Solid green = ready, hollow ring = preparing, destructive red = failed. */
export function OrgStatusDot({ status, label }: { status: RagxStatus; label: string }) {
  return (
    <span
      role="img"
      aria-label={label}
      className={cn(
        "inline-block size-2.5 shrink-0 rounded-full",
        status === "ready" && "bg-success",
        status === "pending" && "border-muted-foreground border-2",
        (status === "failed" || status === "deleting") && "bg-error-solid",
      )}
    />
  );
}

/** The dot with its status word: the second line of the plate and of each switcher row. */
export function OrgStatusLine({ status }: { status: RagxStatus }) {
  const t = useTranslations("orgs");
  const label = t(`status.${status}`);
  return (
    <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
      <OrgStatusDot status={status} label={label} />
      {label}
    </span>
  );
}
