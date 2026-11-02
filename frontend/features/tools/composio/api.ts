import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import { TOOLS_PATHS } from "../contract";
import type { ComposioAccount, ComposioKey, ComposioSettings, ComposioUpdate } from "./types";
export const updateComposio = (orgId: string, input: ComposioUpdate, locale: Locale) =>
  apiFetch<ComposioSettings>(TOOLS_PATHS.composio(orgId), {
    method: "PUT",
    body: JSON.stringify(input),
    locale,
  });
export async function putComposioKey(orgId: string, input: ComposioKey, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.composio(orgId) + "/key", {
    method: "PUT",
    body: JSON.stringify(input),
    locale,
  });
}
export const refreshComposio = (orgId: string, locale: Locale) =>
  apiFetch<ComposioSettings>(TOOLS_PATHS.composio(orgId) + "/refresh", { method: "POST", locale });
export const listComposioAccounts = (orgId: string, locale: Locale) =>
  apiFetch<ComposioAccount[]>(TOOLS_PATHS.composio(orgId) + "/accounts", { locale });
export async function deleteComposio(orgId: string, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.composio(orgId), { method: "DELETE", locale });
}
