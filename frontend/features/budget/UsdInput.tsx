import type { ComponentProps } from "react";

import { Input } from "@/components/ui/Input";
import { cn } from "@/lib/cn";

/** A money field: plain text with a decimal keypad, so `validateUsd` sees exactly what was typed. */
export function UsdInput({ className, ...props }: ComponentProps<typeof Input>) {
  return (
    <Input
      type="text"
      inputMode="decimal"
      autoComplete="off"
      className={cn("tabular", className)}
      {...props}
    />
  );
}
