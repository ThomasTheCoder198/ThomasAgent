import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchAll } from "@/lib/api/client";
import type { KbSourceInput } from "@/lib/core/types";

import {
  GOOGLE_PATHS,
  type GoogleAuthStart,
  type GoogleConnection,
  type GooglePickerConfig,
  type KbSource,
} from "./contract";

export function fetchGoogleConnection(orgId: string, locale: Locale, signal?: AbortSignal) {
  return apiFetch<GoogleConnection>(GOOGLE_PATHS.connection(orgId), { locale, signal });
}

/** Core stores the state + PKCE verifier and answers Google's consent URL, opened in the popup. */
export function startGoogleAuth(orgId: string, locale: Locale) {
  return apiFetch<GoogleAuthStart>(GOOGLE_PATHS.start(orgId), { method: "POST", locale });
}

export async function disconnectGoogle(orgId: string, locale: Locale) {
  await apiFetch<undefined>(GOOGLE_PATHS.connection(orgId), { method: "DELETE", locale });
}

/** A short-lived `drive.file` token for the Picker; fetched per opening, so it is never stale. */
export function fetchPickerConfig(orgId: string, locale: Locale) {
  return apiFetch<GooglePickerConfig>(GOOGLE_PATHS.pickerConfig(orgId), { locale });
}

export function listKbSources(orgId: string, kbId: string, locale: Locale) {
  return apiFetchAll<KbSource>(GOOGLE_PATHS.sources(orgId, kbId), { locale });
}

export function addKbSource(orgId: string, kbId: string, driveFileId: string, locale: Locale) {
  const body: KbSourceInput = { driveFileId };
  return apiFetch<KbSource>(GOOGLE_PATHS.sources(orgId, kbId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
}

export async function syncKbSource(orgId: string, kbId: string, id: string, locale: Locale) {
  await apiFetch<unknown>(GOOGLE_PATHS.sync(orgId, kbId, id), { method: "POST", locale });
}

export async function deleteKbSource(orgId: string, kbId: string, id: string, locale: Locale) {
  await apiFetch<undefined>(GOOGLE_PATHS.source(orgId, kbId, id), { method: "DELETE", locale });
}
