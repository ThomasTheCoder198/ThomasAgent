import type { Capability, Model } from "@/features/registry/types";
import type { components } from "@/lib/core/api.gen";

export type ModelInput = components["schemas"]["ModelInput"];
/** The capabilities core's chat roles use, offered by the model forms; embedding and rerank belong to ragx (O6). */
export const MANUAL_CAPABILITIES: readonly Capability[] = [
  "chat",
  "tools",
  "vision",
  "reasoning",
  "decision",
];
export const MODEL_NUMBER_FIELDS = ["contextWindow", "inputPricePerMTok", "outputPricePerMTok"] as const;
type ModelNumberField = (typeof MODEL_NUMBER_FIELDS)[number];
export type ModelFields = Record<ModelNumberField | "modelRef" | "displayName", string> & {
  capabilities: Capability[];
};
export type ModelField = keyof ModelFields;
export type ModelProblems = Partial<Record<ModelField, "required" | "invalid">>;
export const emptyModelFields = (): ModelFields => ({
  modelRef: "",
  displayName: "",
  capabilities: ["chat"],
  contextWindow: "",
  inputPricePerMTok: "",
  outputPricePerMTok: "",
});

export function validateModel(fields: ModelFields): ModelProblems {
  const problems: ModelProblems = {};
  if (!fields.modelRef.trim()) problems.modelRef = "required";
  if (!fields.capabilities.length) problems.capabilities = "required";
  for (const field of MODEL_NUMBER_FIELDS) {
    if (!fields[field].trim()) continue;
    const value = Number(fields[field]);
    const invalid =
      !Number.isFinite(value) ||
      value < 0 ||
      (field === "contextWindow" && (!Number.isSafeInteger(value) || value <= 0));
    if (invalid) problems[field] = "invalid";
  }
  return problems;
}

export function modelInput(providerId: string, fields: ModelFields): ModelInput {
  const input: ModelInput = {
    providerId,
    modelRef: fields.modelRef.trim(),
    displayName: fields.displayName.trim() || fields.modelRef.trim(),
    capabilities: fields.capabilities,
  };
  for (const field of MODEL_NUMBER_FIELDS) {
    if (fields[field].trim()) input[field] = Number(fields[field]);
  }
  return input;
}

export const modelEditFields = (model: Model): ModelFields => ({
  modelRef: model.modelRef,
  displayName: model.displayName,
  capabilities: model.capabilities,
  contextWindow: model.contextWindow ? String(model.contextWindow) : "",
  inputPricePerMTok: model.inputPricePerMTok === undefined ? "" : String(model.inputPricePerMTok),
  outputPricePerMTok: model.outputPricePerMTok === undefined ? "" : String(model.outputPricePerMTok),
});

/** The edit form always sends every editable field, so a blank number means "unknown" and clears it. */
export function modelPatch(fields: ModelFields): components["schemas"]["LLMModelPatch"] {
  const patch: components["schemas"]["LLMModelPatch"] = {
    displayName: fields.displayName.trim() || fields.modelRef.trim(),
    capabilities: fields.capabilities,
  };
  for (const field of MODEL_NUMBER_FIELDS) patch[field] = fields[field].trim() ? Number(fields[field]) : null;
  return patch;
}
