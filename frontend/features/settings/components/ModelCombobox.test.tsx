import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import type { Model } from "@/features/registry/types";
import messages from "@/messages/en.json";

import { ModelCombobox } from "./ModelCombobox";

const listPage = vi.hoisted(() => vi.fn());
vi.mock("../api", () => ({ listModelsPage: () => listPage }));

const model = (id: string, displayName: string): Model => ({
  id,
  providerId: "p1",
  modelRef: `ref/${id}`,
  displayName,
  capabilities: ["chat", "tools"],
  contextWindow: null,
  source: "sync",
});

afterEach(() => vi.unstubAllGlobals());

describe("ModelCombobox", () => {
  it("loads models from the server and sends the search text as q", async () => {
    stubIntersectionObserver();
    listPage.mockImplementation(async (_cursor: string | null, _limit: number, q: string) => ({
      data: q ? [model("m2", "Match")] : [model("m1", "Alpha")],
      page: { cursor: "next", limit: 20 },
    }));
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ModelCombobox
          control={{ id: "x" } as never}
          role="chat.default"
          providerId="p1"
          providerNames={{ p1: "Acme" }}
          models={[]}
          value={undefined}
          onChange={vi.fn()}
          placeholder="Pick"
          roleLabel="Chat"
        />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("combobox"));
    expect(await screen.findByText("Alpha")).toBeInTheDocument();
    expect(listPage).toHaveBeenCalledWith(null, 20, "", expect.any(AbortSignal));
    await userEvent.type(screen.getByPlaceholderText(messages.settings.searchModel), "ma");
    await waitFor(() => expect(listPage).toHaveBeenCalledWith(null, 20, "ma", expect.any(AbortSignal)));
    expect(await screen.findByText("Match")).toBeInTheDocument();
  });
});
