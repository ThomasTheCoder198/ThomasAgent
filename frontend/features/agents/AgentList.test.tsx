import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import type { Agent } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { AgentList } from "./AgentList";

const listPage = vi.hoisted(() => vi.fn());
vi.mock("./api", () => ({ listAgentsPage: () => listPage }));

const agent = (id: string, name: string) =>
  ({ id, name, description: "", kbName: "KB", kbMissing: false, modelOverrides: {} }) as unknown as Agent;
const models = { names: { m1: "Model One" }, defaultModelId: "m1" };

function list(agents: Agent[], next: string | null) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <AgentList orgId="o1" agents={agents} next={next} models={models} />
    </NextIntlClientProvider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("AgentList", () => {
  it("truncates a 120-character name and keeps it in the title", () => {
    const long = "A".repeat(120);
    list([agent("a1", long)], null);
    const name = screen.getByText(long);
    expect(name.className).toMatch(/truncate/);
    expect(name).toHaveAttribute("title", long);
    expect(screen.queryByRole("searchbox")).toBeNull();
  });

  it("searches on the server once there is more than one page", async () => {
    stubIntersectionObserver();
    listPage.mockResolvedValue({ data: [agent("a2", "Found")], page: { cursor: null, limit: 20 } });
    list([agent("a1", "First")], "n1");
    await userEvent.type(screen.getByRole("searchbox", { name: "Search Agents" }), "fo");
    await waitFor(() => expect(listPage).toHaveBeenCalledWith(null, 20, "fo", expect.any(AbortSignal)));
    expect(await screen.findByText("Found")).toBeInTheDocument();
  });
});
