import { render, screen, waitFor, cleanup } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";
import { ChatOrgContext } from "../ChatOrgContext";
import { citedSource } from "../citation-source";
import { clearPreviewCache } from "../evidence/preview";
import type { Citation } from "../run-view";
import { CitationPassage } from "./CitationPassage";
import { CitationPill } from "./CitationPill";

const source = citedSource({
  n: 1,
  fileName: "Policy.pdf",
  title: "Leave",
  sourceId: "S1",
  locator: {
    fileId: "f",
    kbId: "k",
    fileName: "Policy.pdf",
    kbName: "KB",
    section: ["Leave"],
    pageStart: 1,
    pageEnd: 1,
    blockIds: ["a", "b"],
    score: 1,
    locators: [],
    fileVersion: 2,
  },
} satisfies Citation);
const preview = {
  fileId: "f",
  version: 2,
  provider: "local",
  pageCount: 1,
  blocks: [
    { blockId: "a", text: "Twelve days of leave." },
    { blockId: "b", text: "Apply five days ahead." },
  ],
};
const wrap = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    <ChatOrgContext.Provider value="org">{children}</ChatOrgContext.Provider>
  </NextIntlClientProvider>
);
afterEach(() => {
  cleanup();
  clearPreviewCache();
  vi.unstubAllGlobals();
});

it("fetches only after opening and reuses the preview for other blocks", async () => {
  const fetchMock = vi.fn(async () => new Response(JSON.stringify(preview)));
  vi.stubGlobal("fetch", fetchMock);
  const view = render(wrap(<CitationPill source={source} block={2} onSelect={vi.fn()} />));
  expect(fetchMock).not.toHaveBeenCalled();
  await userEvent.hover(screen.getByRole("button"));
  expect(await screen.findByText("Apply five days ahead.")).toHaveProperty("tagName", "MARK");
  expect(screen.queryByText("Twelve days of leave.")).not.toBeInTheDocument();
  view.unmount();
  render(wrap(<CitationPassage source={source} />));
  await screen.findByText("Twelve days of leave.");
  expect(fetchMock).toHaveBeenCalledTimes(1);
});

it("uses a stored snippet without fetching", () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  render(wrap(<CitationPassage source={{ ...source, snippet: "Stored passage" }} />));
  expect(screen.getByText("Stored passage")).toHaveProperty("tagName", "MARK");
  expect(fetchMock).not.toHaveBeenCalled();
});

it("uses retrieval blocks in memory and honors block k without fetching", () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  render(wrap(<CitationPassage source={{ ...source, blocks: preview.blocks }} block={2} />));
  expect(screen.getByText("Apply five days ahead.")).toHaveProperty("tagName", "MARK");
  expect(screen.queryByText("Twelve days of leave.")).not.toBeInTheDocument();
  expect(fetchMock).not.toHaveBeenCalled();
});

it.each(["error", "stale", "missing"])("retains fallback for %s preview", async (kind) => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      kind === "error"
        ? new Response("{}", { status: 503 })
        : new Response(
            JSON.stringify({
              ...preview,
              version: kind === "stale" ? 3 : 2,
              blocks: kind === "missing" ? [] : preview.blocks,
            }),
          ),
    ),
  );
  const view = render(wrap(<CitationPassage source={source} />));
  expect(view.container.querySelector('[aria-busy="true"]')).toBeInTheDocument();
  await waitFor(() => expect(view.container.querySelector('[aria-busy="true"]')).not.toBeInTheDocument());
  expect(screen.getByText(messages.chat.citationPassageInEvidence)).toBeInTheDocument();
  expect(screen.queryByText("Twelve days of leave.")).not.toBeInTheDocument();
});
