import {
  PROVIDER_PATHS,
  REGISTRY_PATHS,
  type Model,
  type ModelEditableField,
  type Capability,
  type Provider,
  type ProviderInput,
} from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";
import type { components } from "@/lib/core/api.gen";
import type { ModelTestResult } from "@/lib/core/types";

import type { SaveRequest } from "./useRoleDraft";

/** Saves role changes one by one; the first failure stops and is reported, earlier ones stay saved. */
export async function saveRoles(requests: SaveRequest[], locale: Locale): Promise<void> {
  for (const request of requests) {
    await apiFetch<unknown>(request.path, {
      method: request.method,
      body: request.method === "PUT" ? JSON.stringify(request.body) : undefined,
      locale,
    });
  }
}

export const testModel = (id: string, locale: Locale) =>
  apiFetch<ModelTestResult>(PROVIDER_PATHS.modelTest(id), { method: "POST", locale });

export const createProvider = (input: ProviderInput, locale: Locale) =>
  apiFetch<Provider>(PROVIDER_PATHS.providers, { method: "POST", body: JSON.stringify(input), locale });

export const updateProvider = (id: string, input: ProviderInput, locale: Locale) =>
  apiFetch<Provider>(PROVIDER_PATHS.provider(id), { method: "PATCH", body: JSON.stringify(input), locale });

export const deleteProvider = (id: string, locale: Locale) =>
  apiFetch<unknown>(PROVIDER_PATHS.provider(id), { method: "DELETE", locale });

export const syncProvider = (id: string, locale: Locale) =>
  apiFetch<{ added: number; updated: number; skipped: number }>(PROVIDER_PATHS.sync(id), {
    method: "POST",
    locale,
  });

/** Q12: O8's "Sửa" replaces the model's capabilities; core refuses a change that would break a role. */
export const updateCapabilities = (id: string, capabilities: Capability[], locale: Locale) =>
  apiFetch<unknown>(PROVIDER_PATHS.model(id), {
    method: "PATCH",
    body: JSON.stringify({ capabilities }),
    locale,
  });

/** One page of a provider's models, 20 at a time; `q` is matched by core on the display name and the model ref. */
export const listModelsPage =
  (locale: Locale, providerId: string | undefined, capability?: Capability): FetchPage<Model> =>
  async (cursor, limit, q, signal) => {
    const params = new URLSearchParams(pageQuery(limit, cursor, q));
    if (providerId) params.set("providerId", providerId);
    if (capability) params.set("capability", capability);
    const { data, page } = await apiFetchPage<Model[]>(`${REGISTRY_PATHS.models}?${params.toString()}`, {
      locale,
      signal,
    });
    return { data, page };
  };

export const testProvider = (id: string, locale: Locale) =>
  apiFetch<NonNullable<components["responses"]["ProviderTestResult"]["content"]["application/json"]["data"]>>(
    `${PROVIDER_PATHS.provider(id)}/test`,
    { method: "POST", locale },
  );

export const createModel = (input: components["schemas"]["ModelInput"], locale: Locale) =>
  apiFetch<Model>(REGISTRY_PATHS.models, { method: "POST", body: JSON.stringify(input), locale });

/** An edit names only what changes; a null number clears the stored value (unknown). */
export type ModelPatch = components["schemas"]["LLMModelPatch"];

export const updateModel = (id: string, patch: ModelPatch, locale: Locale) =>
  apiFetch<Model>(PROVIDER_PATHS.model(id), { method: "PATCH", body: JSON.stringify(patch), locale });

/** Restores edited fields of a synced model to the provider's last published value. */
export const resetModelFields = (id: string, fields: ModelEditableField[], locale: Locale) =>
  apiFetch<Model>(`${PROVIDER_PATHS.model(id)}/reset`, {
    method: "POST",
    body: JSON.stringify({ fields }),
    locale,
  });

export const deleteModel = (id: string, locale: Locale) =>
  apiFetch<unknown>(PROVIDER_PATHS.model(id), { method: "DELETE", locale });
