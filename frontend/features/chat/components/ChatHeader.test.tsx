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
});
