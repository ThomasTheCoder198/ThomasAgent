import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { DownloadUrl, KbFile, UploadTicket } from "@/lib/ragx/types";

import { RAGX_PATHS } from "./contract";

// The storage leg is shared with chat attachments; KB callers (and their test mocks) keep importing it from here.
export { INTERRUPTED_CODE, NETWORK_CODE, StorageUploadError, postToStorage } from "@/lib/storage/post";

export function presignUpload(orgId: string, kbId: string, file: File, locale: Locale, signal: AbortSignal) {
  return apiFetch<UploadTicket>(RAGX_PATHS.uploads(orgId, kbId), {
    method: "POST",
    body: JSON.stringify({ name: file.name, sizeBytes: file.size }),
    locale,
    signal,
  });
}

/** Idempotent by file id, so a retry or a double click cannot create a second copy (P10). */
export function confirmUpload(
  orgId: string,
  kbId: string,
  fileId: string,
  locale: Locale,
  signal: AbortSignal,
) {
  return apiFetch<KbFile>(RAGX_PATHS.confirm(orgId, kbId, fileId), { method: "POST", locale, signal });
}

export function fetchDownloadUrl(orgId: string, kbId: string, fileId: string, locale: Locale) {
  return apiFetch<DownloadUrl>(RAGX_PATHS.downloadUrl(orgId, kbId, fileId), { locale });
}
