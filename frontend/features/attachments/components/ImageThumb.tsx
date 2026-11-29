"use client";

import { useEffect, useState, type ReactNode } from "react";

import { cn } from "@/lib/cn";

/** The thumbnail's square, in the chip's 4pt grid: 28px plus the chip's 4px padding is exactly its 36px height. */
export const THUMB_CLASS = "size-7";

type ThumbProps = {
  src: string;
  /** The file name: the picture's alt text. */
  name: string;
  /** The type icon: shown while the picture loads and for good if it fails, so the slot never shifts. */
  fallback: ReactNode;
};

/**
 * A small picture in the chip's icon slot. The slot keeps its size throughout: the type icon shows until the picture
 * has loaded, and stays if it cannot be loaded (expired, not ready, core down), with no error text on a quiet tag.
 */
export function ImageThumb({ src, name, fallback }: ThumbProps) {
  const [state, setState] = useState<"loading" | "loaded" | "failed">("loading");
  return (
    <span className={cn(THUMB_CLASS, "relative flex shrink-0 items-center justify-center")}>
      {state !== "loaded" && fallback}
      {state !== "failed" && (
        // eslint-disable-next-line @next/next/no-img-element -- a session-cookie route or a blob: URL; next/image cannot optimise either
        <img
          key={src}
          src={src}
          alt={name}
          loading="lazy"
          decoding="async"
          onLoad={() => setState("loaded")}
          onError={() => setState("failed")}
          className={cn(
            "border-border absolute inset-0 size-full rounded-sm border object-cover",
            state === "loading" && "opacity-0",
          )}
        />
      )}
    </span>
  );
}

/** A draft file's own picture, from the browser's memory: no request. The object URL is revoked on unmount. */
export function useObjectUrl(file: File | undefined): string | undefined {
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    if (!file) return;
    const created = URL.createObjectURL(file);
    // An object URL is a browser resource tied to this file: it can only be created (and revoked) in the effect.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setUrl(created);
    return () => {
      URL.revokeObjectURL(created);
      setUrl(undefined);
    };
  }, [file]);
  return url;
}
