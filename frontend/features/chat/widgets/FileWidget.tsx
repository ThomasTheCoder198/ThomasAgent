import { FileText } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";

import { WIDGET_LINK_REL } from "./CardsWidget";
import type { WidgetOf } from "./schema";

export function FileWidget({ widget }: { widget: WidgetOf<"file"> }) {
  const locale = useLocale();
  const t = useTranslations("chat.widgets");
  return (
    <div className="flex items-start gap-2 text-sm">
      <FileText aria-hidden className="text-muted-foreground mt-1 size-4 shrink-0" />
      <div className="min-w-0 break-words">
        {widget.url ? (
          <a
            href={widget.url}
            target="_blank"
            rel={WIDGET_LINK_REL}
            className="text-link hover:text-foreground inline-flex min-h-11 items-center transition-colors md:min-h-0"
          >
            {widget.name}
          </a>
        ) : (
          <p>{widget.name}</p>
        )}
        <p className="text-muted-foreground text-xs">
          {[
            widget.mimeType,
            widget.sizeBytes !== undefined
              ? t("bytes", { count: new Intl.NumberFormat(locale).format(widget.sizeBytes) })
              : undefined,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
      </div>
    </div>
  );
}
