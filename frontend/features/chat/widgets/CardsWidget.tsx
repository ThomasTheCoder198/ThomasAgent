import { useTranslations } from "next-intl";
import type { WidgetOf } from "./schema";

export const WIDGET_LINK_REL = "noopener noreferrer nofollow";

export function CardsWidget({ widget }: { widget: WidgetOf<"cards"> }) {
  const t = useTranslations("chat.widgets");
  return (
    <div>
      <ul aria-label={t("cards")} className="divide-divider divide-y">
        {widget.items.map((item, index) => (
          <li key={index} className="flex gap-3 py-3 first:pt-0 last:pb-0">
            {item.image && (
              <div className="bg-muted aspect-square w-20 shrink-0 overflow-hidden rounded-sm">
                {/* Untrusted remote images bypass the optimizer and never receive a referrer. */}
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src={item.image}
                  alt={item.title}
                  loading="lazy"
                  referrerPolicy="no-referrer"
                  className="size-full object-cover"
                />
              </div>
            )}
            <div className="min-w-0 text-sm break-words">
              {item.url ? (
                <a
                  href={item.url}
                  target="_blank"
                  rel={WIDGET_LINK_REL}
                  className="text-link inline-flex min-h-11 items-center font-medium transition-colors hover:text-foreground md:min-h-0"
                >
                  {item.title}
                </a>
              ) : (
                <p className="font-medium">{item.title}</p>
              )}
              {item.subtitle && <p className="text-muted-foreground mt-1">{item.subtitle}</p>}
            </div>
          </li>
        ))}
      </ul>
      {widget.omitted > 0 && (
        <p className="text-muted-foreground mt-2 text-xs">{t("moreItems", { count: widget.omitted })}</p>
      )}
    </div>
  );
}
