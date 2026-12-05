import type { ModelChoice } from "@/features/registry/types";

/** What a member's composer gets: no models, so no picker and no `modelId` is ever sent (D11). */
export const MEMBER_MODEL_CHOICE: ModelChoice = {
  models: [],
  defaultModelId: undefined,
  providerNames: {},
  hasModels: false,
};
