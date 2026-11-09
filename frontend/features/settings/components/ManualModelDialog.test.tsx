import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Provider } from "@/features/registry/types";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";
import { ManualModelDialog } from "./ManualModelDialog";

const createModel = vi.fn().mockResolvedValue({ id: "m1" });
const notifyError = vi.fn();
vi.mock("../api", () => ({ createModel: (...args: unknown[]) => createModel(...args) }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: notifyError }) }));
const provider: Provider = {
  id: "p1",
  kind: "anthropic",
  name: "Gateway",
  baseUrl: "https://gateway.example/anthropic",
  enabled: true,
  hasApiKey: true,
  createdAt: "",
  updatedAt: "",
};
const mount = () =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ManualModelDialog provider={provider} onOpenChange={vi.fn()} />
    </NextIntlClientProvider>,
  );

describe("ManualModelDialog", () => {
  beforeEach(() => vi.clearAllMocks());
  it("requires an ID and saves the generated contract body while preserving zero and unknown metadata", async () => {
    mount();
    await userEvent.click(screen.getByRole("button", { name: messages.common.save }));
    expect(screen.getByRole("textbox", { name: messages.settings.modelRef })).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(createModel).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole("textbox", { name: messages.settings.modelRef }), "custom/model");
    await userEvent.type(screen.getByRole("spinbutton", { name: messages.settings.inputPricePerMTok }), "0");
    expect(screen.getByRole("switch", { name: "decision" })).toBeDisabled();
    await userEvent.click(screen.getByRole("switch", { name: "tools" }));
    await userEvent.click(screen.getByRole("button", { name: messages.common.save }));
    expect(createModel).toHaveBeenCalledWith(
      {
        providerId: "p1",
        modelRef: "custom/model",
        displayName: "custom/model",
        capabilities: ["chat", "tools"],
        inputPricePerMTok: 0,
      },
      "en",
    );
  });
  it("keeps the dialog and maps server field errors while preserving the request ID for the error toast", async () => {
    const error = new ApiError(
      ErrorCode.VALIDATION_FAILED,
      "Invalid",
      400,
      { fields: [{ field: "contextWindow", code: "INVALID" }] },
      "req_manual-model-error",
    );
    createModel.mockRejectedValueOnce(error);
    mount();
    await userEvent.type(screen.getByRole("textbox", { name: messages.settings.modelRef }), "model");
    await userEvent.click(screen.getByRole("button", { name: messages.common.save }));
    expect(await screen.findByRole("spinbutton", { name: messages.settings.contextWindow })).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(notifyError).toHaveBeenCalledWith(error);
    expect(screen.getByRole("dialog")).toBeVisible();
  });
});
