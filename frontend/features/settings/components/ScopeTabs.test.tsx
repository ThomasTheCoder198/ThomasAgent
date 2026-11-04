import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import { Tabs } from "@/components/ui/Tabs";
import messages from "@/messages/en.json";

import { ScopeTabs } from "./ScopeTabs";

describe("ScopeTabs", () => {
  it("truncates a 120-character org name, keeps the full name in the title and the badge visible", () => {
    const name = "O".repeat(120);
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <Tabs value="org">
          <ScopeTabs orgName={name} overrides={2} />
        </Tabs>
      </NextIntlClientProvider>,
    );
    const label = screen.getByText(name);
    expect(label.className).toMatch(/truncate/);
    expect(label).toHaveAttribute("title", name);
    expect(screen.getByText(/2/).className).toMatch(/shrink-0/);
  });
});
