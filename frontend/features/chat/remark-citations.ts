/**
 * Turns the model's `[n]` and `[n.k]` (block k of source n, R10) citation markers into `<cite-ref n="…">` elements
 * that the answer renders as source pills. Markers only become pills when a source with that number exists in the
 * message; the block k rides along as `block` for the viewer to use later.
 * The markers already sit after the sentence's punctuation (see citation-normalize), so each pill is wrapped with
 * the word and punctuation before it in a no-wrap span: a pill never starts a line on its own (browsers may break
 * before an inline-block even after U+00A0). Adjacent markers join the same span.
 */
import { CITATION_MARKER } from "./contract";

type Node = {
  type: string;
  value?: string;
  children?: Node[];
  data?: Record<string, unknown>;
  /** On a citeRef: the section it names, which decides whether a repeat collapses into it. */
  section?: string;
};

/** Names the section of source n, so two markers of one section in a cluster become one pill with ×N. */
type SectionOf = (n: number) => string | undefined;

export const CITE_TAG = "cite-ref";
/**
 * The last word and its pills stay on one line, so a pill is never orphaned. Below md a cluster of several pills can be
 * wider than the column, so there the line may break between pills (the no-break space still glues the word to the first).
 */
export const CITE_GROUP_CLASS = "whitespace-nowrap max-md:whitespace-normal";
const LAST_WORD = /(\S+)(\s*)$/;
const NO_BREAK_SPACE = " ";
const LINK_NODE_TYPES = new Set(["link", "linkReference"]);

const text = (value: string): Node => ({ type: "text", value });

const refToken = (n: number, block?: number) => (block === undefined ? `${n}` : `${n}.${block}`);

function citeRef(n: number, block: number | undefined, section: string | undefined): Node {
  const hProperties = block === undefined ? { n } : { n, block };
  return { type: "citeRef", children: [], data: { hName: CITE_TAG, hProperties }, section };
}

/** A repeat of the section: the pill keeps its first marker and lists the others (`more`, e.g. "1.2,3"). */
function absorb(into: Node, n: number, block: number | undefined) {
  const props = into.data?.hProperties as { more?: string };
  props.more = props.more ? `${props.more},${refToken(n, block)}` : refToken(n, block);
}

function group(children: Node[]): Node {
  return {
    type: "citeGroup",
    children,
    data: { hName: "span", hProperties: { className: [CITE_GROUP_CLASS] } },
  };
}

/** Splits the text before a marker into what stays free and the last word (with its punctuation) that travels with the chip. */
function detachLastWord(before: string): { free: string; word: string } {
  const match = LAST_WORD.exec(before);
  if (!match) return { free: before, word: "" };
  const [whole, word = "", space = ""] = match;
  return {
    free: before.slice(0, before.length - whole.length),
    word: space ? `${word}${NO_BREAK_SPACE}` : word,
  };
}

/** Adds a chip: onto the group before it when nothing separates them, else in a new group with its word. */
function addChip(out: Node[], before: string, chip: Node, n: number, block: number | undefined) {
  const previous = out.at(-1);
  if (before === "" && previous?.type === "citeGroup") {
    const twin =
      chip.section === undefined
        ? undefined
        : previous.children?.find((c) => c.type === "citeRef" && c.section === chip.section);
    if (twin) absorb(twin, n, block);
    else previous.children?.push(chip);
    return;
  }
  const { free, word } = detachLastWord(before);
  if (free) out.push(text(free));
  out.push(group([...(word ? [text(word)] : []), chip]));
}

function split(value: string, known: ReadonlySet<number>, sectionOf?: SectionOf): Node[] {
  const out: Node[] = [];
  let last = 0;
  for (const match of value.matchAll(CITATION_MARKER)) {
    const n = Number(match[1]);
    if (!known.has(n)) continue;
    const block = match[2] === undefined ? undefined : Number(match[2]);
    addChip(out, value.slice(last, match.index), citeRef(n, block, sectionOf?.(n)), n, block);
    last = match.index + match[0].length;
  }
  if (last === 0) return [text(value)];
  if (last < value.length) out.push(text(value.slice(last)));
  return out;
}

function walk(node: Node, known: ReadonlySet<number>, sectionOf?: SectionOf) {
  if (!node.children || LINK_NODE_TYPES.has(node.type)) return;
  node.children = node.children.flatMap((child) => {
    if (child.type === "text" && child.value) return split(child.value, known, sectionOf);
    walk(child, known, sectionOf);
    return [child];
  });
}

export function remarkCitations(options: { known: ReadonlySet<number>; sectionOf?: SectionOf }) {
  return (tree: Node) => walk(tree, options.known, options.sectionOf);
}
