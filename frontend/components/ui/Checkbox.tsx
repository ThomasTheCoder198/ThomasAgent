"use client";
import { Checkbox as Primitive } from "radix-ui";
import { Check } from "lucide-react";
import type { ComponentProps } from "react";
import { cn } from "@/lib/cn";
export function Checkbox({ className, ...props }: ComponentProps<typeof Primitive.Root>) {
  return (
    <Primitive.Root
      className={cn(
        "border-input bg-field text-primary focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm border focus-visible:ring-2 disabled:opacity-50",
        className,
      )}
      {...props}
    >
      <Primitive.Indicator>
        <Check className="size-4" />
      </Primitive.Indicator>
    </Primitive.Root>
  );
}
