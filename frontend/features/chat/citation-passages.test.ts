import { expect, it } from "vitest";
import type { ChatPart } from "./contract";
import type { Citation } from "./run-view";
import { citationBlocks } from "./citation-passages";

const citation: Citation = {
  n: 1,
  sourceId: "S1",
  title: "Leave",
  fileName: "Policy",
  locator: {
    fileId: "f",
    fileVersion: 2,
    kbId: "k",
    fileName: "Policy",
    kbName: "KB",
    section: ["Leave"],
    pageStart: null,
    pageEnd: null,
    blockIds: ["b"],
    score: 1,
    locators: [],
  },
};
const part = (overrides = {}): ChatPart => ({
  type: "dynamic-tool",
  toolCallId: "t",
  toolName: "kb_search",
  state: "output-available",
  input: {},
  output: {
    results: [
      {
        source: 1,
        fileId: "f",
        fileVersion: 2,
        blocks: [
          { blockId: "b", text: "Original leave policy" },
          { blockId: "other", text: "Unrelated" },
        ],
        ...overrides,
      },
    ],
  },
});
it("matches source, file, version and only the cited block IDs", () => {
  expect(citationBlocks([part()], citation)).toEqual([{ blockId: "b", text: "Original leave policy" }]);
});
it.each([{ source: 2 }, { fileId: "other" }, { fileVersion: 3 }])(
  "rejects mismatched retrieval %o",
  (overrides) => {
    expect(citationBlocks([part(overrides)], citation)).toBeUndefined();
  },
);
it("reads attachment_search results the same way (fileId = the attachment id)", () => {
  const attachmentPart = { ...part(), toolName: "attachment_search" } as ChatPart;
  expect(citationBlocks([attachmentPart], citation)).toEqual([
    { blockId: "b", text: "Original leave policy" },
  ]);
});
