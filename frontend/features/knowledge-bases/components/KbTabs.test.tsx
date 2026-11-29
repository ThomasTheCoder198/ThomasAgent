import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { CONNECTORS } from "../connectors/registry";
import { KbTabs } from "./KbTabs";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/features/google/api", () => ({
  fetchGoogleConnection: vi.fn().mockResolvedValue({
    configured: true,
    status: "connected",
    email: "owner@example.com",
    connectedAt: null,
  }),
}));
vi.mock("@/components/Orb", () => ({ Orb: () => null }));

const show = (tab: "list" | "connectors") =>
  render(
    <NextIntlClientProvider locale="en" messages={messages} timeZone="UTC">
      <KbTabs orgId="o1" tab={tab} list={<p>the KB list</p>} />
    </NextIntlClientProvider>,
  );

beforeEach(() => router.replace.mockReset());

describe("KbTabs", () => {
  it("shows the list by default and navigates to ?tab=connectors on click", async () => {
    show("list");
    expect(screen.getByText("the KB list")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Connectors" }));
    expect(router.replace).toHaveBeenCalledWith("/orgs/o1/knowledge-bases?tab=connectors", { scroll: false });
  });

  it("the connectors tab lists the registry, Google Drive first", async () => {
    show("connectors");
    expect(screen.queryByText("the KB list")).not.toBeInTheDocument();
    expect(CONNECTORS.map((c) => c.id)).toEqual(["google-drive"]);
    expect(screen.getByRole("heading", { name: "Google Drive" })).toBeInTheDocument();
    expect(await screen.findByText("owner@example.com")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Knowledge Bases" }));
    expect(router.replace).toHaveBeenCalledWith("/orgs/o1/knowledge-bases", { scroll: false });
  });
});
