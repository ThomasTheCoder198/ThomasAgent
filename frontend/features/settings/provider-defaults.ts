import type { ProviderKind } from "@/features/registry/types";

/** Core defaults; local endpoints are editable starting points, Azure is deployment-specific. */
export const PROVIDER_BASE_URLS: Record<ProviderKind, string> = {
  openrouter: "https://openrouter.ai/api/v1",
  openai: "https://api.openai.com/v1",
  anthropic: "https://api.anthropic.com/v1",
  google: "https://generativelanguage.googleapis.com/v1beta",
  azure: "",
  ollama: "http://localhost:11434/v1",
  openai_compatible: "http://localhost:8000/v1",
  cohere: "https://api.cohere.com/v2",
  voyage: "https://api.voyageai.com/v1",
  jina: "https://api.jina.ai/v1",
  typesafe: "https://api.typesafe.ai/v1",
};
