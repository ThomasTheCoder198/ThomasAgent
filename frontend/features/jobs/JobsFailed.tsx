"use client";

import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";

/** A failed read is an error with a retry, never an empty list that would read as "nothing failed". */
export function JobsFailed({ message, requestId }: { message?: string; requestId?: string }) {
  const t = useTranslations("jobs");
  const common = useTranslations("common");
  const errors = useTranslations("errors");
  const router = useRouter();
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col items-start gap-4 px-4 pb-12 md:px-6 lg:px-8">
      <InlineAlert title={t("loadFailed")} detail={message}>
        {requestId && (
          <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
            {errors("requestId", { id: requestId })}
          </p>
        )}
      </InlineAlert>
      <Button variant="outline" onClick={() => router.refresh()}>
        {common("retry")}
      </Button>
    </div>
  );
}
