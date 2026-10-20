import { RAGX_PATHS } from "@/features/knowledge-bases/contract";
import type { Locale } from "@/i18n/config";
import { apiFetchJson } from "@/lib/api/client";
import type { FilePreview } from "@/lib/ragx/types";

/** Switching citations is instant while a version's preview stays cached for the page lifetime. */
const cache = new Map<string, Promise<FilePreview>>();
const UNKNOWN_VERSION = "unknown";

export function loadPreview(
  orgId: string,
  kbId: string,
  fileId: string,
  fileVersion: number | undefined,
  locale: Locale,
  signal?: AbortSignal,
): Promise<FilePreview> {
  // Block ids are positional; a new version must not reuse the old preview's text.
  const key = `${orgId}/${kbId}/${fileId}@${fileVersion ?? UNKNOWN_VERSION}`;
  const hit = cache.get(key);
  if (hit) return hit;
  const pending = apiFetchJson<FilePreview>(RAGX_PATHS.preview(orgId, kbId, fileId), { locale, signal });
  cache.set(key, pending);
  pending.catch(() => cache.delete(key));
  return pending;
}

export function clearPreviewCache() {
  cache.clear();
}
