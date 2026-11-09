import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";
import type { Model, Provider } from "@/features/registry/types";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

const api = vi.hoisted(() => ({ list: vi.fn(), update: vi.fn(), remove: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("../api", () => ({
  listModelsPage: () => api.list,
  updateModel: api.update,
  deleteModel: api.remove,
}));

import { ProviderModelsDialog } from "./ProviderModelsDialog";

const provider = { id: "p1", name: "Gateway", kind: "anthropic" } as Provider;
const model: Model = {
  id: "m1",
  providerId: "p1",
  modelRef: "mimo-v2-pro",
  displayName: "MiMo",
  capabilities: ["chat"],
  contextWindow: 128000,
  inputPricePerMTok: 1,
  source: "manual",
};

function renderDialog() {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <ProviderModelsDialog provider={provider} onOpenChange={() => undefined} />
    </NextIntlClientProvider>,
  );
}

describe("ProviderModelsDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.list.mockResolvedValue({ data: [model], page: { cursor: null, limit: 20 } });
  });

  it("edits a model with the read-only ID and clears a blank price", async () => {
    api.update.mockResolvedValue(model);
    const user = userEvent.setup();
    renderDialog();
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    const ref = screen.getByLabelText(en.settings.modelRef);
    expect(ref).toHaveAttribute("readonly");
    await user.clear(screen.getByLabelText(en.settings.inputPricePerMTok));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.update).toHaveBeenCalled());
    expect(api.update.mock.calls[0]?.[1]).toMatchObject({
      displayName: "MiMo",
      contextWindow: 128000,
      inputPricePerMTok: null,
      outputPricePerMTok: null,
    });
  });

  it("shows the in-use refusal inline when deleting", async () => {
    api.remove.mockRejectedValue(new ApiError(ErrorCode.LLM_MODEL_IN_USE, "in use", 409));
    const user = userEvent.setup();
    renderDialog();
    await user.click(await screen.findByRole("button", { name: en.settings.deleteModel }));
    await user.click(screen.getAllByRole("button", { name: en.settings.deleteModel }).at(-1)!);
    expect(await screen.findByText(en.settings.modelInUse)).toBeInTheDocument();
  });
});
