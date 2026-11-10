import type { ComponentProps } from "react";

import { Input } from "@/components/ui/Input";
import { cn } from "@/lib/cn";

/** An Input with its unit inside the right edge, so every cap column lines up whatever the unit is. */
export function UnitInput({ unit, className, ...props }: ComponentProps<typeof Input> & { unit: string }) {
  return (
    <div className="relative w-full max-w-xs">
      <Input {...props} className={cn("pr-14", className)} />
      <span className="text-muted-foreground tabular pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm">
        {unit}
      </span>
    </div>
  );
}
