import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { SourceList } from "./components/SourceList";
import type { KbSource } from "./contract";

vi.mock("./api", () => ({ syncKbSource: vi.fn(), deleteKbSource: vi.fn() }));

const source: KbSource = {
  id: "s1",
  kbId: "k1",
  kind: "google_doc",
  driveFileId: "drive-s1",
  name: "Doc s1",
  fileId: null,
  status: "auth_required",
  errorCode: null,
  modifiedTime: "2026-11-21T08:00:00Z",
  lastSyncedAt: "2026-11-21T09:00:00Z",
};
const list = (
  <SourceList
    orgId="o1"
    kbId="k1"
    sources={[source]}
    google={{ state: { status: "loading" }, connect: vi.fn() } as never}
    label="Sources"
    onChange={vi.fn()}
    onRemoved={vi.fn()}
  />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);
const rowMenu = () => screen.queryByRole("button", { name: /Doc s1/ });

describe("Google sources controls", () => {
  it("gives a knowledge_bases.read member the rows with no row menu", () => {
    render(intl(<AsMember codes={["knowledge_bases.read"]}>{list}</AsMember>));
    expect(screen.getByText("Doc s1")).toBeVisible();
    expect(rowMenu()).toBeNull();
  });

  it("gives knowledge_bases.update the row menu", () => {
    render(intl(<AsMember codes={["knowledge_bases.update"]}>{list}</AsMember>));
    expect(rowMenu()).not.toBeNull();
  });

  it("keeps the row menu for the platform admin", () => {
    render(intl(<AsAdmin>{list}</AsAdmin>));
    expect(rowMenu()).not.toBeNull();
  });
});
