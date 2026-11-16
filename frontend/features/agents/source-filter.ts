import type { AgentSource } from "./tool-source";

/** Vietnamese search parity with core's f_unaccent_fold. */
export function foldSourceSearch(text: string): string {
  return text.normalize("NFD").replace(/\p{M}/gu, "").replace(/[đĐ]/g, "d").toLowerCase();
}

/** Only draft rows pinned in On need a local match; core filters persisted rows and counts. */
export function matchesSearch(source: AgentSource, q: string): boolean {
  const text = foldSourceSearch(q.trim());
  return (
    !text ||
    foldSourceSearch(source.name).includes(text) ||
    (source.slug ? foldSourceSearch(source.slug).includes(text) : false)
  );
}
