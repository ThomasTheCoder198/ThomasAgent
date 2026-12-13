import { useEffect, useState } from "react";

import { LIST_SEARCH_DEBOUNCE_MS } from "@/lib/pagination";

/** Debounced copy of `value`: a list refetches only once typing pauses. */
export function useDebouncedValue(value: string): string {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    if (value === debounced) return;
    const timer = setTimeout(() => setDebounced(value), LIST_SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [value, debounced]);
  return debounced;
}
