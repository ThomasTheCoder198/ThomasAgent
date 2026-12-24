"use client";

import { useEffect, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react";

/**
 * Which bar's tooltip is open. A mouse or pen hovers it open and out. A finger has no hover and `pointerleave` fires
 * as it lifts, so for touch a tap toggles the bar and it stays until a second tap, a tap outside the chart, or Escape.
 */
export function useActiveBar(wrapper: RefObject<HTMLElement | null>) {
  const [active, setActive] = useState<number>();
  useEffect(() => {
    const clearOnOutsideTap = (event: PointerEvent) => {
      if (event.pointerType === "touch" && !wrapper.current?.contains(event.target as Node)) {
        setActive(undefined);
      }
    };
    const clearOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setActive(undefined);
    };
    document.addEventListener("pointerdown", clearOnOutsideTap);
    document.addEventListener("keydown", clearOnEscape);
    return () => {
      document.removeEventListener("pointerdown", clearOnOutsideTap);
      document.removeEventListener("keydown", clearOnEscape);
    };
  }, [wrapper]);
  return {
    active,
    // A finger's pointerenter comes right before its pointerdown (the toggle), so hover ignores touch.
    hover: (index: number, event: ReactPointerEvent<Element>) => {
      if (event.pointerType !== "touch") setActive(index);
    },
    press: (index: number, event: ReactPointerEvent<Element>) => {
      if (event.pointerType === "touch") setActive((current) => (current === index ? undefined : index));
    },
    leave: (event: ReactPointerEvent<Element>) => {
      if (event.pointerType !== "touch") setActive(undefined);
    },
  };
}
