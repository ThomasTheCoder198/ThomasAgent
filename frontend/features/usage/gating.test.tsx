import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { UsageFilters } from "./UsageFilters";

vi.mock("./OrgFilter", () => ({ OrgFilter: () => <button type="button">org filter</button> }));

const filters = (
  <UsageFilters
    range={{ from: "2026-11-01", to: "2026-11-08" }}
    today="2026-11-08"
    org={{ id: "o1", name: "Demo" }}
    selected={{ id: "o1", name: "Demo" }}
    orgId="o1"
    onNavigate={vi.fn()}
  />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);

describe("usage org filter", () => {
  it("is not rendered for a member, who sees their own org only", () => {
    render(intl(<AsMember codes={["usage.read"]}>{filters}</AsMember>));
    expect(screen.queryByRole("button", { name: "org filter" })).toBeNull();
  });

  it("is rendered for the platform admin", () => {
    render(intl(<AsAdmin>{filters}</AsAdmin>));
    expect(screen.getByRole("button", { name: "org filter" })).toBeVisible();
  });
});
