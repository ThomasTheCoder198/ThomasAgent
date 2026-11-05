/**
 * Repairs where the model put its `[n]` / `[n.k]` markers, on the client, so stored history reads right too (no
 * migration). The rule the renderer draws by: a marker cluster sits right after the final punctuation of the
 * sentence it supports, never as a label in front of it. Markers whose source is unknown, code spans and
 * non-numeric brackets such as `[S9-datalab.md]` are left alone.
 */
const SENTENCE_END = "[.!?…]";
// Non-capturing: the `replace` callbacks below rely on fixed group positions.
const MARKER = "\\[\\d+(?:\\.\\d+)?\\]";
const CLUSTER = new RegExp(`(?:${MARKER})+`, "g");
const MARKER_ONE = /\[(\d+)(?:\.\d+)?\]/g;
/** `[1]` or `[1] [S9-x.md] [Setup]` (optionally bold) opening a line or list item, then an optional dash. */
const LABEL =
  /^(\s*(?:[-*+]\s+|\d+[.)]\s+)?)(?:\*\*|__)?((?:\[[^\]\n]+\]\s*)+)(?:\*\*|__)?\s*[–—:-]*\s*(\S.*)$/;
const PUNCT_AFTER = new RegExp(`[ \\t]*((?:${MARKER})+)(${SENTENCE_END}+)`, "g");
const SPACE_BEFORE = new RegExp(`(${SENTENCE_END})[ \\t]+((?:${MARKER})+)`, "g");
/** A cluster the model glued to the next sentence ("thêm.[1]Nhân"): the chip needs a space after it. */
const GLUED = new RegExp(`((?:${MARKER})+)(?=[\\p{L}\\p{N}])`, "gu");
/** A line that holds nothing but known markers. */
const MARKER_ONLY = new RegExp(`^\\s*((?:${MARKER})+)\\s*$`);
const FENCE = /^\s*```/;
const CODE_SPAN = /(```[\s\S]*?```|`[^`\n]*`)/;

/** `String.split` with a capture group alternates prose (even) and the captured code span (odd). */
const SPLIT_PERIOD = 2;

type Known = ReadonlySet<number>;

const numbersIn = (cluster: string) => [...cluster.matchAll(MARKER_ONE)].map((m) => Number(m[1]));
const allKnown = (cluster: string, known: Known) => numbersIn(cluster).every((n) => known.has(n));

function dedupe(cluster: string): string {
  return [...new Set(cluster.match(MARKER_ONE) ?? [])].join("");
}

/** A leading label's numeric markers move to the end of the line's sentence. */
function moveLabel(line: string, known: Known): string {
  const match = LABEL.exec(line);
  if (!match) return line;
  const [, prefix = "", label = "", rest = ""] = match;
  const markers = (label.match(MARKER_ONE) ?? []).filter((m) =>
    known.has(Number(m.slice(1, -1).split(".")[0])),
  );
  if (markers.length === 0) return line;
  return `${prefix}${rest.trimEnd()}${markers.join("")}`;
}

/** Punctuation first, then the cluster: `[1].` and `. [1]` both become `.[1]`; repeated markers collapse. */
function settleCluster(line: string, known: Known): string {
  return line
    .replace(PUNCT_AFTER, (whole, cluster: string, punct: string) =>
      allKnown(cluster, known) ? `${punct}${cluster}` : whole,
    )
    .replace(SPACE_BEFORE, (whole, punct: string, cluster: string) =>
      allKnown(cluster, known) ? `${punct}${cluster}` : whole,
    )
    .replace(CLUSTER, (cluster) => (allKnown(cluster, known) ? dedupe(cluster) : cluster))
    .replace(GLUED, (cluster) => (allKnown(cluster, known) ? `${cluster} ` : cluster));
}

/**
 * A marker-only line repeats what the answer already cited (models like to close with a "[2][1]" summary line):
 * it is dropped when every number was cited earlier, otherwise only the unseen ones join the end of the sentence
 * before it, so no cluster stands alone on its own line (FB-6 D2).
 */
const isBlank = (line: string | undefined) => (line ?? "").trim() === "";

function popBlanks(out: string[]): string[] {
  const blanks: string[] = [];
  while (out.length > 0 && isBlank(out.at(-1))) blanks.push(out.pop() ?? "");
  return blanks;
}

/** Appends the unseen markers of a marker-only line to the sentence before it, keeping the gap that separated them. */
function attachToPrevious(out: string[], fresh: string[], line: string) {
  const blanks = popBlanks(out);
  if (out.length === 0) {
    out.push(...blanks, line);
    return;
  }
  out[out.length - 1] += fresh.join("");
  out.push(...blanks);
}

/** The cluster's markers whose source number no earlier line has cited. */
function unseenMarkers(cluster: string, seen: ReadonlySet<number>): string[] {
  const markers = [...new Set(cluster.match(MARKER_ONE) ?? [])];
  return markers.filter((m) => !seen.has(numbersIn(m)[0] ?? 0));
}

/**
 * A marker-only line repeats what the answer already cited (models like to close with a "[2][1]" summary line):
 * it is dropped when every number was cited earlier, otherwise only the unseen ones join the end of the sentence
 * before it, so no cluster stands alone on its own line (FB-6 D2).
 */
function foldMarkerOnlyLines(text: string, known: Known): string {
  const out: string[] = [];
  const seen = new Set<number>();
  let inFence = false;
  const lines = text.split("\n");
  lines.forEach((line, index) => {
    if (FENCE.test(line)) inFence = !inFence;
    const only = inFence ? undefined : MARKER_ONLY.exec(line)?.[1];
    if (only === undefined || !allKnown(only, known)) {
      numbersIn(line).forEach((n) => seen.add(n));
      out.push(line);
      return;
    }
    const fresh = unseenMarkers(only, seen);
    if (fresh.length > 0) attachToPrevious(out, fresh, line);
    // Nothing follows a dropped closing line: the gap before it goes too.
    else if (index === lines.length - 1) popBlanks(out);
    fresh.forEach((m) => seen.add(numbersIn(m)[0] ?? 0));
  });
  return out.join("\n");
}

function normalizeProse(prose: string, known: Known, atLineStart: boolean): string {
  return prose
    .split("\n")
    .map((line, index) => {
      // The first line of a segment that follows inline code is mid-line: no label rule there.
      const labelled = index === 0 && !atLineStart ? line : moveLabel(line, known);
      return settleCluster(labelled, known);
    })
    .join("\n");
}

export function normalizeCitations(text: string, known: Known): string {
  if (known.size === 0 || !text.includes("[")) return text;
  const parts = text.split(CODE_SPAN);
  let atLineStart = true;
  const joined = parts
    .map((part, index) => {
      const isCode = index % SPLIT_PERIOD === 1;
      const out = isCode ? part : normalizeProse(part, known, atLineStart);
      atLineStart = isCode ? false : part.endsWith("\n") || (part === "" && atLineStart);
      return out;
    })
    .join("");
  return foldMarkerOnlyLines(joined, known);
}
