import type { components, operations } from "@/lib/core/api.gen";
export type ComposioSettings = components["schemas"]["ComposioSettings"];
export type ComposioAccount = components["schemas"]["ComposioAccount"];
export type ComposioUpdate = components["schemas"]["ComposioSettingsUpdate"];
export type ComposioKey = operations["putComposioKey"]["requestBody"]["content"]["application/json"];
