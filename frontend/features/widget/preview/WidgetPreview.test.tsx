import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";

import { fieldsOf } from "../draft";
import { WidgetPreview } from "./WidgetPreview";

// Production loads the generated bundle over HTTP; tests build the same module from the widget sources.
vi.mock("./previewBundle", async (original) => ({
  ...(await original<typeof import("./previewBundle")>()),
  loadPreviewBundle: () => import("../../../../widget/src/preview/entry"),
}));

const FIELDS = fieldsOf({
  enabled: false,
  allowedOrigins: [],
  citationVisibility: "snippet",
  identityForm: "off",
  greeting: "Hello there",
  accentColor: "#112233",
  locale: "en",
  dailyUsd: null,
  visitorDailyUsd: null,
  retentionDays: 30,
} as never);

function view(fields = FIELDS) {
  return (
    <NextIntlClientProvider locale="en" messages={en}>
      <WidgetPreview orgId="o" agentId="a" agentName="Sales bot" fields={fields} />
    </NextIntlClientProvider>
  );
}
const shadowOf = () => screen.getByRole("dialog").querySelector("div.min-h-0")?.shadowRoot;

describe("WidgetPreview", () => {
  it("opens the bot from its bubble, shows the draft greeting, says it is a preview", async () => {
    const user = userEvent.setup();
    render(view());
    const bubble = screen.getByRole("button", { name: "Open bot preview" });
    expect(bubble).toHaveAttribute("aria-expanded", "false");
    await user.click(bubble);
    expect(screen.getByRole("dialog", { name: "Bot preview" })).toHaveTextContent("Not counted as a visitor");
    await vi.waitFor(() => expect(shadowOf()?.textContent).toContain("Hello there"), { timeout: 5000 });
    expect(shadowOf()?.textContent).toContain("Sales bot");
  });

  it("follows an unsaved edit without a save", async () => {
    const user = userEvent.setup();
    const { rerender } = render(view());
    await user.click(screen.getByRole("button", { name: "Open bot preview" }));
    await vi.waitFor(() => expect(shadowOf()?.textContent).toContain("Hello there"), { timeout: 5000 });
    rerender(view({ ...FIELDS, greeting: "Changed greeting" }));
    await vi.waitFor(() => expect(shadowOf()?.textContent).toContain("Changed greeting"), { timeout: 5000 });
  });

  it("closes on Escape and returns focus to the bubble", async () => {
    const user = userEvent.setup();
    render(view());
    await user.click(screen.getByRole("button", { name: "Open bot preview" }));
    await vi.waitFor(() => expect(shadowOf()?.textContent).toContain("Hello there"), { timeout: 5000 });
    const box = shadowOf()?.querySelector("textarea");
    await act(async () => {
      box?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, composed: true }));
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "Open bot preview" })).toHaveFocus();
  });
});
