import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import type { KnowledgeBase } from "@/lib/ragx/types";
import messages from "@/messages/en.json";

import { KbPicker } from "./KbPicker";

const listPage = vi.hoisted(() => vi.fn());
vi.mock("@/features/knowledge-bases/api", () => ({ listKnowledgeBasesPage: () => listPage }));

const kb = (id: string, name: string) => ({ id, name }) as KnowledgeBase;

afterEach(() => vi.unstubAllGlobals());

describe("KbPicker", () => {
  it("loads KBs 20 at a time inside the popover, the next page on scroll, and picks one", async () => {
    const io = stubIntersectionObserver();
    listPage
      .mockResolvedValueOnce({ data: [kb("k1", "Alpha")], page: { cursor: "c1", limit: 20 } })
      .mockResolvedValueOnce({ data: [kb("k2", "Beta")], page: { cursor: null, limit: 20 } });
    const onChange = vi.fn();
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <KbPicker control={{ id: "x" } as never} orgId="o1" value={kb("k1", "Alpha")} onChange={onChange} />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("combobox"));
    expect(await screen.findByRole("option", { name: /Alpha/ })).toBeInTheDocument();
    expect(listPage).toHaveBeenCalledWith(null, 20, "", expect.any(AbortSignal));
    act(() => io.show());
    await userEvent.click(await screen.findByRole("option", { name: /Beta/ }));
    expect(listPage).toHaveBeenLastCalledWith("c1", 20, "", expect.any(AbortSignal));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ id: "k2" }));
  });
});
