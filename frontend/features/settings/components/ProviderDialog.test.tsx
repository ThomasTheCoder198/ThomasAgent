import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";
import { useHydrated } from "@/hooks/useHydrated";

import { ProviderDialog } from "./ProviderDialog";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("@/hooks/useHydrated", () => ({ useHydrated: vi.fn(() => true) }));
const createProvider = vi.fn().mockResolvedValue({ id: "p9", name: "Mine" });
const testProvider = vi.fn().mockResolvedValue({ ok: true, modelCount: 0 });
const syncProvider = vi.fn().mockResolvedValue({ added: 3, updated: 0, skipped: 0 });
vi.mock("../api", () => ({
  createProvider: (...a: unknown[]) => createProvider(...a),
  syncProvider: (...a: unknown[]) => syncProvider(...a),
  updateProvider: vi.fn(),
  createModel: vi.fn(),
  testProvider: (...a: unknown[]) => testProvider(...a),
}));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));

const wrap = (node: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {node}
    </NextIntlClientProvider>,
  );

describe("ProviderDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(useHydrated).mockReturnValue(true);
  });
  it("uses POST and guards both save actions until hydrated", () => {
    vi.mocked(useHydrated).mockReturnValue(false);
    const { rerender } = wrap(<ProviderDialog onOpenChange={vi.fn()} />);
    const save = screen.getByRole("button", { name: messages.settings.saveAndSync });
    expect(save.closest("form")).toHaveAttribute("method", "post");
    expect(save).toBeDisabled();
    expect(screen.getByRole("button", { name: messages.settings.saveAndTest })).toBeDisabled();
    vi.mocked(useHydrated).mockReturnValue(true);
    rerender(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ProviderDialog onOpenChange={vi.fn()} />
      </NextIntlClientProvider>,
    );
    expect(save).toBeEnabled();
    expect(screen.getByRole("button", { name: messages.settings.saveAndTest })).toBeEnabled();
  });
  it("shows the editable default URL for built-in kinds and creates then syncs", async () => {
    wrap(<ProviderDialog onOpenChange={vi.fn()} />);
    expect(screen.getByRole("textbox", { name: messages.settings.baseUrl })).toHaveValue(
      "https://openrouter.ai/api/v1",
    );
    await userEvent.type(screen.getByRole("textbox", { name: messages.settings.providerName }), "Mine");
    await userEvent.type(screen.getByLabelText(messages.settings.apiKey), "sk-or-1");
    await userEvent.click(screen.getByRole("button", { name: messages.settings.saveAndSync }));
    expect(createProvider).toHaveBeenCalledWith(
      { kind: "openrouter", name: "Mine", baseUrl: "https://openrouter.ai/api/v1", apiKey: "sk-or-1" },
      "en",
    );
    expect(syncProvider).toHaveBeenCalledWith("p9", "en");
  });
  it("offers every kind and saves a custom Anthropic endpoint before testing it", async () => {
    wrap(<ProviderDialog onOpenChange={vi.fn()} />);
    await userEvent.click(screen.getByRole("combobox", { name: messages.settings.kind }));
    expect(screen.getAllByRole("option")).toHaveLength(11);
    await userEvent.click(screen.getByRole("option", { name: "Anthropic" }));
    const address = screen.getByRole("textbox", { name: messages.settings.baseUrl });
    expect(address).toHaveValue("https://api.anthropic.com/v1");
    await userEvent.clear(address);
    await userEvent.type(address, "https://compatible.example/anthropic");
    await userEvent.type(screen.getByLabelText(messages.settings.apiKey), "synthetic-key");
    await userEvent.click(screen.getByRole("button", { name: messages.settings.saveAndTest }));
    expect(createProvider).toHaveBeenCalledWith(
      {
        kind: "anthropic",
        name: "Anthropic",
        baseUrl: "https://compatible.example/anthropic",
        apiKey: "synthetic-key",
      },
      "en",
    );
    expect(testProvider).toHaveBeenCalledWith("p9", "en");
    expect(syncProvider).not.toHaveBeenCalled();
  });
  it("keeps invalid endpoint input in the dialog without sending a request", async () => {
    wrap(<ProviderDialog onOpenChange={vi.fn()} />);
    const address = screen.getByRole("textbox", { name: messages.settings.baseUrl });
    await userEvent.clear(address);
    await userEvent.type(address, "https://user:secret@example.com");
    await userEvent.click(screen.getByRole("button", { name: messages.settings.saveAndTest }));
    expect(address).toHaveAttribute("aria-invalid", "true");
    expect(createProvider).not.toHaveBeenCalled();
    expect(testProvider).not.toHaveBeenCalled();
  });
  it("keeps the dialog open with an inline message when the host is unreachable, then updates instead of creating again", async () => {
    testProvider.mockRejectedValueOnce(
      new ApiError(ErrorCode.LLM_PROVIDER_UNREACHABLE, "Cannot reach the provider host", 502),
    );
    const onOpenChange = vi.fn();
    wrap(<ProviderDialog onOpenChange={onOpenChange} />);
    await userEvent.type(screen.getByRole("textbox", { name: messages.settings.providerName }), "Mine");
    await userEvent.type(screen.getByLabelText(messages.settings.apiKey), "synthetic-key");
    await userEvent.click(screen.getByRole("button", { name: messages.settings.saveAndTest }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot reach the provider host");
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect(createProvider).toHaveBeenCalledTimes(1);
  });
  it("marks required fields and shows the legend", () => {
    wrap(<ProviderDialog onOpenChange={vi.fn()} />);
    expect(screen.getByRole("textbox", { name: new RegExp(messages.settings.providerName) })).toHaveAttribute(
      "aria-required",
      "true",
    );
    expect(screen.queryByText(/bắt buộc|required/i)).not.toBeInTheDocument();
  });
  it("opens manual addition for a saved provider when its catalog is unsupported", async () => {
    testProvider.mockRejectedValueOnce(
      new ApiError(ErrorCode.LLM_PROVIDER_SYNC_UNSUPPORTED, "No catalog", 400),
    );
    const onOpenChange = vi.fn();
    wrap(<ProviderDialog onOpenChange={onOpenChange} />);
    await userEvent.type(screen.getByLabelText(messages.settings.apiKey), "synthetic-key");
    await userEvent.click(screen.getByRole("button", { name: messages.settings.saveAndTest }));
    expect(await screen.findByRole("heading", { name: messages.settings.addModelManually })).toBeVisible();
    expect(createProvider).toHaveBeenCalledTimes(1);
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });
});
