import { micromark } from "micromark";

// Raw HTML is escaped as text, and images and reference definitions are not needed in a chat
// bubble (an image would also let model output fetch remote URLs). build.mjs drops the same
// constructs from the bundle; this list keeps tests and production identical.
const DISABLED_CONSTRUCTS = ["htmlFlow", "htmlText", "labelStartImage", "definition"];

export function renderMarkdown(markdown: string): string {
  return micromark(markdown, {
    allowDangerousHtml: false,
    allowDangerousProtocol: false,
    extensions: [{ disable: { null: DISABLED_CONSTRUCTS } }],
  });
}
