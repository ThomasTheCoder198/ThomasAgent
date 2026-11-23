// @vitest-environment node
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  ATTACHMENT_EXTENSIONS,
  ATTACHMENT_MAX_FILE_BYTES,
  ATTACHMENT_MAX_PER_CONVERSATION,
  ATTACHMENT_MAX_PER_MESSAGE,
  ATTACHMENT_URL_SCHEME,
  validateAttachments,
} from "./upload-rules";

const contract = JSON.parse(
  readFileSync(fileURLToPath(new URL("../../../contracts/chat-attachment.json", import.meta.url)), "utf8"),
) as {
  maxPerMessage: number;
  maxPerConversation: number;
  maxFileBytes: number;
  extensions: string[];
  urlScheme: string;
};

const file = (name: string, size = 10) => ({ name, size });

describe("attachment upload rules", () => {
  it("match contracts/chat-attachment.json", () => {
    expect(ATTACHMENT_MAX_PER_MESSAGE).toBe(contract.maxPerMessage);
    expect(ATTACHMENT_MAX_PER_CONVERSATION).toBe(contract.maxPerConversation);
    expect(ATTACHMENT_MAX_FILE_BYTES).toBe(contract.maxFileBytes);
    expect([...ATTACHMENT_EXTENSIONS]).toEqual(contract.extensions);
    expect(ATTACHMENT_URL_SCHEME).toBe(contract.urlScheme);
  });

  it("refuses 100 MB + 1 byte and an .exe before any byte leaves the browser", () => {
    const { accepted, problems } = validateAttachments(
      [file("big.pdf", ATTACHMENT_MAX_FILE_BYTES + 1), file("virus.exe"), file("ok.PDF")],
      { message: 0, conversation: 0 },
    );
    expect(accepted.map((f) => f.name)).toEqual(["ok.PDF"]);
    expect(problems).toEqual([
      { reason: "size", name: "big.pdf" },
      { reason: "type", name: "virus.exe" },
    ]);
  });

  it("accepts exactly 100 MB and refuses an empty file", () => {
    const { accepted, problems } = validateAttachments(
      [file("edge.pdf", ATTACHMENT_MAX_FILE_BYTES), file("empty.txt", 0)],
      { message: 0, conversation: 0 },
    );
    expect(accepted.map((f) => f.name)).toEqual(["edge.pdf"]);
    expect(problems).toEqual([{ reason: "empty", name: "empty.txt" }]);
  });

  it("keeps the first files up to 20 per message and refuses the 21st", () => {
    const files = Array.from({ length: 3 }, (_, i) => file(`f${i}.txt`));
    const { accepted, problems } = validateAttachments(files, {
      message: ATTACHMENT_MAX_PER_MESSAGE - 2,
      conversation: ATTACHMENT_MAX_PER_MESSAGE - 2,
    });
    expect(accepted.map((f) => f.name)).toEqual(["f0.txt", "f1.txt"]);
    expect(problems).toEqual([{ reason: "perMessage" }]);
  });

  it("refuses files past 100 in the conversation", () => {
    const { accepted, problems } = validateAttachments([file("a.txt"), file("b.txt")], {
      message: 0,
      conversation: ATTACHMENT_MAX_PER_CONVERSATION - 1,
    });
    expect(accepted.map((f) => f.name)).toEqual(["a.txt"]);
    expect(problems).toEqual([{ reason: "perConversation" }]);
  });
});
