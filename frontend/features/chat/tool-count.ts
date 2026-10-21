import { KB_TOOL_NAMES, type ChatScope } from "./contract";

/** The tools an Agent can really call: the four KB tools while its KB exists, none once it was deleted (2b-5 I1). */
export function toolCountOf(scope: ChatScope): number {
  const sources = scope.kb.missing
    ? scope.toolSources.filter((source) => source.line !== "kb")
    : scope.toolSources;
  return sources.reduce((sum, source) => sum + (source.line === "kb" ? KB_TOOL_NAMES.length : 1), 0);
}
