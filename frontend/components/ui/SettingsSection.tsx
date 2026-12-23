import type { ReactNode } from "react";

import { cn } from "@/lib/cn";
import { staggerStyle } from "@/lib/stagger";

type Props = {
  /** An anchor other pages can link to (`/settings#budget-guard`). */
  id?: string;
  title: ReactNode;
  hint?: string;
  /** A control that belongs to the row as a whole (a primary button), kept under the hint on the left. */
  action?: ReactNode;
  children: ReactNode;
  className?: string;
  /** The row's first control is a lone 36px button, field or segmented control: the title then shares its centre line from lg. */
  alignControl?: boolean;
  /** Position among the rows that enter together; later rows start a beat after earlier ones. */
  index?: number;
};

/**
 * One settings row: what it is on the left, the control on the right (1fr : 2fr from lg, stacked on phones).
 * By default the title sits on the first text line of the control side (a field label or a sentence).
 * `alignControl` is for a row that opens with one button, field or segmented control: from lg the title line is as tall as that control,
 * so the two share a centre line instead of sitting 6px apart at the top edge.
 */
export function SettingsSection({
  id,
  title,
  hint,
  action,
  children,
  className,
  alignControl,
  index = 0,
}: Props) {
  return (
    <section
      id={id}
      style={staggerStyle(index)}
      className={cn(
        "animate-rise border-divider grid scroll-mt-16 gap-4 border-b py-6 first:pt-0 last:border-b-0 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] lg:gap-8",
        className,
      )}
    >
      <div>
        <h2 className={cn("text-base font-semibold", alignControl && "lg:flex lg:min-h-9 lg:items-center")}>
          {title}
        </h2>
        {hint && (
          <p className={cn("text-muted-foreground mt-1 text-sm leading-relaxed", alignControl && "lg:mt-0")}>
            {hint}
          </p>
        )}
        {action && <div className="mt-3">{action}</div>}
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  );
}
