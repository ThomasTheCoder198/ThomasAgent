"use client";

import { Label as LabelPrimitive } from "radix-ui";
import type { ComponentProps } from "react";

import { cn } from "@/lib/cn";

export function Label({
  className,
  required,
  children,
  ...props
}: ComponentProps<typeof LabelPrimitive.Root> & { required?: boolean }) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      data-required={required ? "" : undefined}
      className={cn(
        "flex items-center gap-2 text-sm leading-snug font-medium select-none peer-disabled:cursor-not-allowed peer-disabled:opacity-60",
        // A pseudo-element with empty alt text: decoration only, and not part of the label text that tests and tools match.
        required && "after:text-destructive after:-ml-1 after:content-['*'/'']",
        className,
      )}
      {...props}
    >
      {children}
    </LabelPrimitive.Root>
  );
}

/** The asterisk is decoration: the control carries aria-required, so a screen reader hears it once. */
export function RequiredMark() {
  return (
    <span data-slot="required-mark" aria-hidden="true" className="text-destructive -ml-1">
      *
    </span>
  );
}
