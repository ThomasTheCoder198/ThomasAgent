import { renderMarkdown } from "../markdown";
import type { Strings } from "../i18n";
import type { WidgetCitationLocator } from "../../types";

export type Source = WidgetCitationLocator & { fileId?: string; blockIds?: string[] };

const MARKER = /\[(?<n>\d+)(?:\.(?<k>\d+))?\]/g;
// A run of adjacent markers becomes one set of pills after the sentence.
const MARKER_RUN = /\[\d+(?:\.\d+)?\](?:[ ,]*\[\d+(?:\.\d+)?\])*/g;
// Word joiner: keeps the pill on the line of the word before it.
const GLUE = "\u2060";
const SKIP_INSIDE = "a,code,pre,button";
const FILE_GLYPH =
  '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 1.5h6l3 3v10h-9zM9.5 1.5v3h3" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>';

/** Citation locators the server attached to an assistant message, by marker number. */
export function sourcesOf(parts: Array<Record<string, unknown>>): Map<number, Source> {
  const sources = new Map<number, Source>();
  for (const part of parts) {
    if (part.type !== "source-document") continue;
    const meta = (part.providerMetadata as { thomas?: Source } | undefined)?.thomas;
    if (meta && typeof meta.n === "number") sources.set(meta.n, meta);
  }
  return sources;
}

export const sectionName = (source: Source): string =>
  source.section[source.section.length - 1] || source.title;

interface Group {
  source: Source;
  block?: number;
  count: number;
}

function groupMarkers(run: string, sources: Map<number, Source>): Group[] {
  const groups = new Map<string, Group>();
  for (const match of run.matchAll(MARKER)) {
    const source = sources.get(Number(match.groups?.n));
    if (!source) continue;
    const key = sectionName(source);
    const group = groups.get(key);
    if (group) group.count++;
    else
      groups.set(key, {
        source,
        block: match.groups?.k ? Number(match.groups.k) : undefined,
        count: 1,
      });
  }
  return [...groups.values()];
}

function pill(group: Group, t: Strings): HTMLButtonElement {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "pill";
  button.dataset.n = String(group.source.n);
  const name = sectionName(group.source);
  button.setAttribute(
    "aria-label",
    `${t.source}: ${name}${group.count > 1 ? `, ${group.count} ${t.repeats}` : ""}`,
  );
  button.insertAdjacentHTML("beforeend", FILE_GLYPH);
  const label = document.createElement("span");
  label.className = "pill-name";
  label.textContent = name;
  button.append(label);
  if (group.count > 1) {
    const count = document.createElement("span");
    count.textContent = `×${group.count}`;
    button.append(count);
  }
  return button;
}

function linkMarkers(root: HTMLElement, sources: Map<number, Source>, t: Strings): void {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (!node.parentElement?.closest(SKIP_INSIDE) && node.nodeValue?.includes("[")) {
      nodes.push(node as Text);
    }
  }
  for (const node of nodes) {
    const text = node.nodeValue ?? "";
    const out = document.createDocumentFragment();
    let last = 0;
    for (const match of text.matchAll(MARKER_RUN)) {
      const groups = groupMarkers(match[0], sources);
      if (!groups.length) continue;
      out.append(text.slice(last, match.index).replace(/\s+$/, "") + GLUE);
      for (const group of groups) out.append(pill(group, t));
      last = (match.index ?? 0) + match[0].length;
    }
    if (!last) continue;
    out.append(text.slice(last));
    node.replaceWith(out);
  }
}

/** Sanitised markdown, with `[n]` markers turned into section pills (no numbered roundels). */
export function renderAnswer(
  container: HTMLElement,
  text: string,
  sources: Map<number, Source>,
  t: Strings,
): void {
  container.innerHTML = renderMarkdown(text);
  for (const a of container.querySelectorAll("a")) {
    a.target = "_blank";
    a.rel = "noopener noreferrer nofollow";
  }
  linkMarkers(container, sources, t);
}
