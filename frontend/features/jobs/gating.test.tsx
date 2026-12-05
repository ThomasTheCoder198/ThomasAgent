import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { DeadLetterSourceList } from "@/lib/core/types";
import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { DeadLetterTable } from "./DeadLetterTable";

const list = {
  source: "ragx:thomas.ingest.requested",
  status: "ok",
  entries: [
    {
      id: "e1",
      replayable: true,
      ids: { fileId: "f1" },
      failedAt: "2026-10-10T00:00:00Z",
      deliveries: 3,
      requestId: "req_1",
      error: "boom",
    },
  ],
} as unknown as DeadLetterSourceList;

const table = (
  <DeadLetterTable
    list={list}
    pending={undefined}
    onReplay={vi.fn()}
    onReplayAll={vi.fn()}
    onDiscard={vi.fn()}
  />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);

describe("failed jobs controls", () => {
  it("gives a debug.read member the list with no replay, replay-all or discard", () => {
    render(intl(<AsMember codes={["debug.read"]}>{table}</AsMember>));
    expect(screen.getAllByRole("listitem").length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: messages.jobs.replay })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.jobs.replayAll })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.jobs.discard })).toBeNull();
  });

  it("shows replay with debug.update and discard with debug.delete, independently", () => {
    render(intl(<AsMember codes={["debug.update"]}>{table}</AsMember>));
    expect(screen.getByRole("button", { name: messages.jobs.replay })).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.jobs.discard })).toBeNull();
  });

  it("keeps every control for the platform admin", () => {
    render(intl(<AsAdmin>{table}</AsAdmin>));
    expect(screen.getByRole("button", { name: messages.jobs.replay })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.jobs.replayAll })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.jobs.discard })).toBeVisible();
  });
});
