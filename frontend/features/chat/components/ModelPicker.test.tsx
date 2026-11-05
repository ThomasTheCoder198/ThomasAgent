import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import type { Model } from "@/features/registry/types";
import messages from "@/messages/en.json";

import { ModelPicker } from "./ModelPicker";

const listPage = vi.hoisted(() => vi.fn());
const listModelsPage = vi.hoisted(() => vi.fn());
vi.mock("@/features/settings/api", () => ({ listModelsPage }));

const model = (id: string, displayName: string, providerId: string): Model => ({
  id,
  providerId,
  modelRef: `ref/${id}`,
  displayName,
  capabilities: ["chat"],
  contextWindow: null,
  source: "sync",
});

describe("ModelPicker", () => {
  it("pages chat models, searches on the server and tells same-named models apart by provider", async () => {
    stubIntersectionObserver();
    listModelsPage.mockReturnValue(listPage);
    listPage.mockImplementation(async (_cursor: string | null, _limit: number, q: string) => ({
      data: q
        ? [model("m3", "Match", "p1")]
        : [model("m1", "GPT-5 mini", "p1"), model("m2", "GPT-5 mini", "p2")],
      page: { cursor: "next", limit: 20 },
    }));
    const onModelChange = vi.fn();
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ModelPicker
          hasModels
          models={[]}
          providerNames={{ p1: "Acme", p2: "Borealis" }}
          modelId={undefined}
          onModelChange={onModelChange}
        />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("combobox", { name: "Model" }));
    expect(listModelsPage).toHaveBeenCalledWith(expect.anything(), undefined, "chat");
    expect(await screen.findByText("Acme")).toBeInTheDocument();
    expect(screen.getByText("Borealis")).toBeInTheDocument();
    expect(listPage).toHaveBeenCalledWith(null, 20, "", expect.any(AbortSignal));
    await userEvent.type(screen.getByPlaceholderText(messages.chat.searchModel), "ma");
    await waitFor(() => expect(listPage).toHaveBeenCalledWith(null, 20, "ma", expect.any(AbortSignal)));
    await userEvent.click(await screen.findByText("Match"));
    expect(onModelChange).toHaveBeenCalledExactlyOnceWith("m3");
  });
});
