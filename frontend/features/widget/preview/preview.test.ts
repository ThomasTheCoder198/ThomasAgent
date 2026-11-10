import { describe, expect, it } from "vitest";

import type { ChatClient, ChatState } from "../../../../widget/src/frame/client/chat-client";
import { fieldsOf } from "../draft";
import { previewConfigOf, restrictCitations } from "./preview";

const SAVED = {
  enabled: false,
  allowedOrigins: [],
  citationVisibility: "snippet",
  identityForm: "off",
  greeting: "Xin chào",
  accentColor: null,
  locale: "vi",
  dailyUsd: null,
  visitorDailyUsd: null,
  retentionDays: 30,
} as never;

describe("previewConfigOf", () => {
  it("follows the unsaved fields and names the agent", () => {
    const fields = {
      ...fieldsOf(SAVED),
      greeting: "  Hello  ",
      accent: "#112233",
      locale: "en" as const,
      identity: "optional" as const,
      citation: "viewer" as const,
    };
    expect(previewConfigOf(fields, "Sales bot")).toEqual({
      agentName: "Sales bot",
      greeting: "Hello",
      accentColor: "#112233",
      locale: "en",
      identityForm: "optional",
      citationVisibility: "viewer",
    });
  });

  it("drops an invalid or empty accent instead of painting it", () => {
    expect(previewConfigOf({ ...fieldsOf(SAVED), accent: "red" }, "A").accentColor).toBeNull();
    expect(previewConfigOf({ ...fieldsOf(SAVED), accent: "" }, "A").accentColor).toBeNull();
  });
});

function fakeClient(state: ChatState): ChatClient {
  return {
    state,
    send: async () => {},
    stop: async () => {},
    load: async () => {},
    reset: () => {},
    onChange(listener) {
      listener(state);
      return () => {};
    },
  };
}
const SOURCE = {
  type: "source-document",
  sourceId: "S1",
  providerMetadata: {
    thomas: {
      n: 1,
      title: "T",
      fileName: "f.pdf",
      section: ["A"],
      snippet: "s",
      kbName: "secret",
      fileId: "f1",
      blockIds: ["b1"],
    },
  },
};
const STATE: ChatState = {
  conversationId: "c",
  status: "ready",
  requiresIdentity: false,
  messages: [{ id: "m", role: "assistant", parts: [{ type: "text", text: "x [1]" }, SOURCE] }],
};
const locator = (client: ChatClient) =>
  (client.state.messages[0]?.parts[1] as { providerMetadata: { thomas: Record<string, unknown> } })
    .providerMetadata.thomas;

describe("restrictCitations", () => {
  it("numbers a source from its sourceId and titles it, as core's operator stream carries no n", () => {
    const part = {
      type: "source-document",
      sourceId: "S7",
      title: "Doc › Sec",
      providerMetadata: { thomas: { fileName: "d.pdf", section: ["Sec"], kbName: "x" } },
    };
    const client = fakeClient({ ...STATE, messages: [{ id: "m", role: "assistant", parts: [part] }] });
    const meta = (
      restrictCitations(client, () => "snippet").state.messages[0]?.parts[0] as {
        providerMetadata: { thomas: unknown };
      }
    ).providerMetadata.thomas;
    expect(meta).toEqual({ n: 7, title: "Doc › Sec", fileName: "d.pdf", section: ["Sec"], snippet: "" });
  });

  it("shows visitors only what their citation setting allows (snippet: no file or block ids)", () => {
    const thomas = locator(restrictCitations(fakeClient(STATE), () => "snippet"));
    expect(thomas).toEqual({ n: 1, title: "T", fileName: "f.pdf", section: ["A"], snippet: "s" });
  });

  it("keeps file and block ids for the viewer setting, still hiding other fields", () => {
    const thomas = locator(restrictCitations(fakeClient(STATE), () => "viewer"));
    expect(thomas).toMatchObject({ fileId: "f1", blockIds: ["b1"] });
    expect(thomas).not.toHaveProperty("kbName");
  });

  it("reads the setting at call time so a draft edit applies to the open chat", () => {
    let visibility: "snippet" | "viewer" = "snippet";
    const client = restrictCitations(fakeClient(STATE), () => visibility);
    expect(locator(client)).not.toHaveProperty("fileId");
    visibility = "viewer";
    expect(locator(client)).toHaveProperty("fileId");
  });
});
