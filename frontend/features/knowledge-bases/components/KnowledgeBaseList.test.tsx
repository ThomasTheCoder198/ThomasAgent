import { act, render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import messages from "@/messages/en.json";
import type { KnowledgeBase } from "@/lib/ragx/types";

import { KnowledgeBaseList } from "./KnowledgeBaseList";

const listPage = vi.hoisted(() => vi.fn());
vi.mock("../api", () => ({ listKnowledgeBasesPage: () => listPage }));

const kb = (id: string, name: string): KnowledgeBase =>
  ({
    id,
    name,
    isDefault: false,
    fileCount: 1,
    embeddingModel: "m",
    embeddingDims: 3,
  }) as KnowledgeBase;

afterEach(() => vi.unstubAllGlobals());

describe("KnowledgeBaseList", () => {
  it("truncates a 120-character name with the full name in the title, and loads the next page on scroll", async () => {
    const io = stubIntersectionObserver();
    listPage.mockResolvedValue({ data: [kb("k2", "Second")], page: { cursor: null, limit: 20 } });
    const long = "K".repeat(120);
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <KnowledgeBaseList orgId="o1" items={[kb("k1", long)]} next="n1" />
      </NextIntlClientProvider>,
    );
    const name = screen.getByText(long);
    expect(name.className).toMatch(/truncate/);
    expect(name).toHaveAttribute("title", long);
    act(() => io.show());
    expect(await screen.findByText("Second")).toBeInTheDocument();
    expect(listPage).toHaveBeenCalledWith("n1", 20, "", expect.any(AbortSignal));
  });
});
