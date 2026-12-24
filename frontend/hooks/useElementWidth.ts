"use client";

import { useLayoutEffect, useRef, useState } from "react";

/** Before the first measurement (and in tests, which have no layout) a chart assumes a desktop column. */
const FALLBACK_WIDTH = 720;

/** The element's rendered width, followed as it resizes. */
export function useElementWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(FALLBACK_WIDTH);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const measure = () => setWidth(element.getBoundingClientRect().width || FALLBACK_WIDTH);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}
