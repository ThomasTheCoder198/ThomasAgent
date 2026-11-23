import type { KbSearchOutput } from "@/lib/ragx/types";
import { ATTACHMENT_SEARCH_TOOL, KB_TOOLS, type ChatPart } from "./contract";
import type { Citation } from "./run-view";

/** Tools whose output carries numbered passages: KB search, and attachment search with the same shape. */
const PASSAGE_TOOLS: ReadonlySet<string> = new Set([KB_TOOLS.search, ATTACHMENT_SEARCH_TOOL]);

/** Match the original retrieval, including its version, rather than newer positional block IDs. */
export function citationBlocks(parts: readonly ChatPart[], citation: Citation) {
  const locator = citation.locator;
  if (!locator) return undefined;
  for (const part of parts) {
    if (
      part.type !== "dynamic-tool" ||
      !PASSAGE_TOOLS.has(part.toolName) ||
      part.state !== "output-available"
    )
      continue;
    const output = part.output as KbSearchOutput | undefined;
    if (!Array.isArray(output?.results)) continue;
    const result = output.results.find(
      (item) =>
        item.source === citation.n &&
        item.fileId === locator.fileId &&
        (locator.fileVersion === undefined || item.fileVersion === locator.fileVersion),
    );
    if (Array.isArray(result?.blocks))
      return result.blocks.filter(
        (item) => locator.blockIds.includes(item.blockId) && typeof item.text === "string",
      );
  }
  return undefined;
}
