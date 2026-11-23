"use client";

import { useEffect, useRef, useState } from "react";

const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes("Files") ?? false;

type Options = {
  /** False while the target cannot take files (a chat run is streaming): the drag still shows, the drop is dropped. */
  enabled?: boolean;
};

/**
 * Any file dragged over the page counts: returns true while one is over the window (Escape clears it) and hands the
 * dropped files to `onFiles`. The drop is always swallowed, so the browser never opens the file in place of the page.
 *
 * Window-level: exactly one owner may be mounted at a time. The KB page (`UploadDropZone`) and the chat surface
 * (`Composer`) are separate routes and never mount together; a third owner must keep that true.
 */
export function useWindowDrop(onFiles: (files: File[]) => void, { enabled = true }: Options = {}) {
  const [dragging, setDragging] = useState(false);
  const latest = useRef({ onFiles, enabled });
  useEffect(() => {
    latest.current = { onFiles, enabled };
  });
  useEffect(() => {
    let depth = 0;
    const enter = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      depth += 1;
      setDragging(true);
    };
    const over = (e: DragEvent) => hasFiles(e) && e.preventDefault();
    const leave = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setDragging(false);
    };
    const drop = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      depth = 0;
      setDragging(false);
      if (latest.current.enabled) latest.current.onFiles(Array.from(e.dataTransfer?.files ?? []));
    };
    const escape = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      depth = 0;
      setDragging(false);
    };
    const handlers = { dragenter: enter, dragover: over, dragleave: leave, drop, keydown: escape } as const;
    for (const [name, handler] of Object.entries(handlers))
      window.addEventListener(name, handler as EventListener);
    return () => {
      for (const [name, handler] of Object.entries(handlers))
        window.removeEventListener(name, handler as EventListener);
    };
  }, []);
  return dragging;
}
