import type { components } from "@/lib/core/api.gen";
export type ComposioSettings = components["schemas"]["ComposioSettings"] & {
  tools?: components["schemas"]["Tool"][];
};
export type ComposioAccount = components["schemas"]["ComposioAccount"];
export type ComposioUpdate = components["schemas"]["ComposioSettingsUpdate"];
