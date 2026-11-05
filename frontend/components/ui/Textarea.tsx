import type { ComponentProps } from "react";

import { cn } from "@/lib/cn";

import { fieldFocus } from "./focus";

/** Same skin as Input; grows with its content. */
export function Textarea({ className, ...props }: ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        fieldFocus,
        "border-input bg-field text-foreground placeholder:text-muted-foreground aria-invalid:border-destructive md:text-body block field-sizing-content min-h-20 w-full rounded-sm border px-3 py-2 text-base leading-relaxed transition-[color,border-color,box-shadow] duration-150 disabled:cursor-not-allowed disabled:opacity-60",
        className,
      )}
      {...props}
    />
  );
}
