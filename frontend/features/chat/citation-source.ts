import type { Citation } from "./run-view";

/** What a citation pill and its card show about one source: the section is the pill's name, `full` the tooltip. */
export type CitedSource = {
  n: number;
  /** The section name, else the file name without its extension. */
  section: string;
  /** `file › section › …`, as in the tooltip and the card header. */
  full: string;
  pageStart: number | null;
  /** The cited blocks' text when core stored it (widget runs); a core chat has none, and the card says where to read it. */
  snippet: string | undefined;
};

const EXTENSION = /\.[^./\\]+$/;

export function citedSource(c: Citation): CitedSource {
  const path = c.locator?.section ?? [];
  const section = path.at(-1) ?? (c.fileName.replace(EXTENSION, "") || c.title);
  return {
    n: c.n,
    section,
    full: [c.fileName, ...path].join(" › "),
    pageStart: c.locator?.pageStart ?? null,
    snippet: c.locator?.snippet,
  };
}
