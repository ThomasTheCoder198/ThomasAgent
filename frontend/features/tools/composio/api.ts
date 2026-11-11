import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import { TOOLS_PATHS } from "../contract";
import type {
  ComposioAccount,
  ComposioConnect,
  ComposioSettings,
  ComposioToolkitStatus,
  ComposioUpdate,
} from "./types";
export const updateComposio = (orgId: string, input: ComposioUpdate, locale: Locale) =>
  apiFetch<ComposioSettings>(TOOLS_PATHS.composio(orgId), {
    method: "PUT",
    body: JSON.stringify(input),
    locale,
  });
export const refreshComposio = (orgId: string, locale: Locale) =>
  apiFetch<ComposioSettings>(TOOLS_PATHS.composio(orgId) + "/refresh", {
    method: "POST",
    locale,
  });
export const listComposioAccounts = (orgId: string, locale: Locale) =>
  apiFetch<ComposioAccount[]>(TOOLS_PATHS.composio(orgId) + "/accounts", { locale });
export async function deleteComposio(orgId: string, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.composio(orgId), { method: "DELETE", locale });
}
/** Enables the toolkit for the org and returns the one link to open (none for a toolkit that needs no account). */
export const connectToolkit = (orgId: string, slug: string, locale: Locale) =>
  apiFetch<ComposioConnect>(TOOLS_PATHS.composioToolkit(orgId, slug) + "/connect", {
    method: "POST",
    locale,
  });
/** The live state of one toolkit: what the page polls while the user authorizes. */
export const getToolkitStatus = (orgId: string, slug: string, locale: Locale, signal?: AbortSignal) =>
  apiFetch<ComposioToolkitStatus>(TOOLS_PATHS.composioToolkit(orgId, slug), { locale, signal });
export async function disconnectToolkit(orgId: string, slug: string, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.composioToolkit(orgId, slug) + "/account", { method: "DELETE", locale });
}
