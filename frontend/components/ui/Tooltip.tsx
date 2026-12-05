"use client";

import { Tooltip as Primitive } from "radix-ui";
import type { ComponentProps } from "react";

import { cn } from "@/lib/cn";

/** Opens quickly: a locked control's reason should not make the person wait. */
const OPEN_DELAY_MS = 150;
const SIDE_OFFSET_PX = 6;

export function TooltipProvider({
  delayDuration = OPEN_DELAY_MS,
  ...props
}: ComponentProps<typeof Primitive.Provider>) {
  return <Primitive.Provider delayDuration={delayDuration} {...props} />;
}

export function Tooltip(props: ComponentProps<typeof Primitive.Root>) {
  return <Primitive.Root data-slot="tooltip" {...props} />;
}

export function TooltipTrigger(props: ComponentProps<typeof Primitive.Trigger>) {
  return <Primitive.Trigger data-slot="tooltip-trigger" {...props} />;
}

/** A floating layer: soft lift shadow and the popover surface, no arrow. */
export function TooltipContent({
  className,
  sideOffset = SIDE_OFFSET_PX,
  ...props
}: ComponentProps<typeof Primitive.Content>) {
  return (
    <Primitive.Portal>
      <Primitive.Content
        data-slot="tooltip-content"
        sideOffset={sideOffset}
        className={cn(
          "bg-popover text-popover-foreground border-border shadow-lift z-50 max-w-64 rounded-sm border px-3 py-2 text-xs leading-snug",
          className,
        )}
        {...props}
      />
    </Primitive.Portal>
  );
}
