import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/vi.json";

import { ChatHeader } from "./ChatHeader";

vi.mock("next/navigation", () => ({ usePathname: () => "/chat/c1" }));
vi.mock("@/features/shell/MenuButton", () => ({ MenuButton: () => null }));

describe("ChatHeader", () => {
  it("names an untitled stored conversation in its heading", () => {
    render(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <ChatHeader title="" agentName="Agent" />
      </NextIntlClientProvider>,
    );
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(messages.shell.untitled);
  });
  // Its 36 characters cannot shrink, so on a phone they pushed the bar past the screen and made the chat scroll sideways.
  it("keeps the run id off phone widths", () => {
    render(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <ChatHeader title="T" runId="e1443b4a-e086-4ca0-b2fc-b001f7a0dc34" />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText("e1443b4a-e086-4ca0-b2fc-b001f7a0dc34")).toHaveClass("hidden", "sm:inline");
  });
});
