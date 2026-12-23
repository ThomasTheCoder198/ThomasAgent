"use client";

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";

export type RemovedRecents = { removed: ReadonlySet<string>; remove: (id: string) => void };

const RemovedRecentsContext = createContext<RemovedRecents | null>(null);

function useRemovedState(): RemovedRecents {
  const [removed, setRemoved] = useState<ReadonlySet<string>>(new Set());
  const remove = useCallback((id: string) => setRemoved((current) => new Set(current).add(id)), []);
  return useMemo(() => ({ removed, remove }), [removed, remove]);
}

/**
 * Holds the deleted ids above the sidebar. The drawer mounts a new list on every opening, from the server's rows of
 * the page load, and a server refresh would drop a run that is still going.
 */
export function RemovedRecentsProvider({ children }: { children: ReactNode }) {
  return (
    <RemovedRecentsContext.Provider value={useRemovedState()}>{children}</RemovedRecentsContext.Provider>
  );
}

/** The shell's deleted ids; a list outside a shell keeps its own. */
export function useRemovedRecents(): RemovedRecents {
  const own = useRemovedState();
  return useContext(RemovedRecentsContext) ?? own;
}
