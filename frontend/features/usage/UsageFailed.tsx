"use client";

import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { PageHeader } from "@/features/shell/PageHeader";

import { UsageFilters, type FilterProps } from "./UsageFilters";

type Props = Omit<FilterProps, "onNavigate"> & {
  /** Core's own message (localized): for a refused range it says what is wrong with it. */
  message: string;
  requestId?: string;
  /** Core refused the range itself, so asking again cannot work; the presets above are the way out. */
  refused: boolean;
};

/**
 * A failed read is an error under the page header, never an empty chart that would read as "$0". The filters stay
 * so a refused or failing range can always be replaced by a preset; Retry only for failures that can pass.
 */
export function UsageFailed({ message, requestId, refused, ...filters }: Props) {
  const t = useTranslations("usage");
  const common = useTranslations("common");
  const errors = useTranslations("errors");
  const router = useRouter();
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} />
      <div className="mx-auto w-full max-w-5xl px-4 pb-12 md:px-6 lg:px-8">
        <UsageFilters {...filters} onNavigate={(href) => router.push(href)} />
        <div className="flex flex-col items-start gap-4">
          <InlineAlert title={t("loadFailed")} detail={message}>
            {requestId && (
              <p className="text-muted-foreground tabular mt-0.5 text-xs break-all">
                {errors("requestId", { id: requestId })}
              </p>
            )}
          </InlineAlert>
          {!refused && (
            <Button variant="outline" onClick={() => router.refresh()}>
              {common("retry")}
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
