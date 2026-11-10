import type { ChatClient, ChatState } from "../../../../widget/src/frame/client/chat-client";
import type { WidgetConfigPublic } from "../../../../widget/src/types";
import { WIDGET_ACCENT_PATTERN } from "../contract";
import type { WidgetFields } from "../draft";

type Visibility = WidgetConfigPublic["citationVisibility"];
type Part = ChatState["messages"][number]["parts"][number];

const LOCATOR_NAMESPACE = "thomas";
// Core's FilterPart allowlist for public replies: the operator stream carries more (KB name, ids) that visitors never get.
const SNIPPET_FIELDS = ["n", "title", "fileName", "section", "pageStart", "pageEnd", "snippet"];
const VIEWER_FIELDS = [...SNIPPET_FIELDS, "fileId", "blockIds"];

/** What the widget would show right now: the unsaved fields, not the stored widget. */
export function previewConfigOf(fields: WidgetFields, agentName: string): WidgetConfigPublic {
  const accent = fields.accent.trim();
  return {
    agentName,
    greeting: fields.greeting.trim(),
    accentColor: WIDGET_ACCENT_PATTERN.test(accent) ? accent : null,
    locale: fields.locale,
    identityForm: fields.identity,
    citationVisibility: fields.citation,
  };
}

const SOURCE_ID = /^S(\d+)$/;

const sourceNumber = (part: Part): number | undefined => {
  const digits = SOURCE_ID.exec(String(part.sourceId ?? ""))?.[1];
  return digits === undefined ? undefined : Number(digits);
};

/** The operator's source part with the visitor-facing locator: core numbers it in `sourceId` (`S{n}`), not in the locator. */
export function locatorOf(part: Part): Record<string, unknown> | undefined {
  if (part.type !== "source-document") return undefined;
  const meta = part.providerMetadata as Record<string, Record<string, unknown>> | undefined;
  const locator = meta?.[LOCATOR_NAMESPACE];
  if (!locator) return undefined;
  return {
    ...locator,
    n: locator.n ?? sourceNumber(part),
    title: locator.title ?? part.title ?? locator.fileName,
    // The frame writes these into the sheet as-is; absent values would print "undefined".
    section: locator.section ?? [],
    snippet: locator.snippet ?? "",
  };
}

function restrictPart(part: Part, visibility: Visibility): Part {
  const locator = locatorOf(part);
  if (!locator) return part;
  const allowed = visibility === "viewer" ? VIEWER_FIELDS : SNIPPET_FIELDS;
  const kept = Object.fromEntries(
    Object.entries(locator).filter(([field, value]) => allowed.includes(field) && value !== undefined),
  );
  return { ...part, providerMetadata: { [LOCATOR_NAMESPACE]: kept } };
}

/**
 * The operator's chat stream is unfiltered; visitors get core's allowlisted projection. `visibility` is read on every
 * state read so an edit to the setting takes effect in a conversation that is already open.
 */
export function restrictCitations(client: ChatClient, visibility: () => Visibility): ChatClient {
  const project = (state: ChatState): ChatState => ({
    ...state,
    messages: state.messages.map((message) => ({
      ...message,
      parts: message.parts.map((part) => restrictPart(part, visibility())),
    })),
  });
  return {
    get state() {
      return project(client.state);
    },
    send: (text) => client.send(text),
    stop: () => client.stop(),
    load: (id) => client.load(id),
    reset: () => client.reset(),
    onChange: (listener) => client.onChange((state) => listener(project(state))),
  };
}
