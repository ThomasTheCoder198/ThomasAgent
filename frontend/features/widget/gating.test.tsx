import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { Widget } from "@/lib/core/types";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { WidgetTab } from "./components/WidgetTab";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("./api", () => ({
  putWidget: vi.fn(),
  rotateWidgetKey: vi.fn(),
  deleteWidget: vi.fn(),
  listVisitors: vi.fn().mockResolvedValue({ items: [], nextCursor: null }),
}));
// The preview boots an iframe bundle; the controls around it are what is under test.
vi.mock("./preview/WidgetPreview", () => ({ WidgetPreview: () => <div /> }));

const widget = {
  id: "w1",
  agentId: "a1",
  publicKey: "wk_abc",
  enabled: true,
  allowedOrigins: ["https://shop.example.com"],
  citationVisibility: "snippet",
  identityForm: "off",
  greeting: "Hi",
  accentColor: null,
  locale: "en",
  dailyUsd: 5,
  visitorDailyUsd: null,
  retentionDays: 90,
  embedSnippet: "<script></script>",
  todaySpendUsd: 0,
  createdAt: "2026-11-04T00:00:00Z",
  updatedAt: "2026-11-04T00:00:00Z",
} as Widget;

const tab = (data: Widget | null) => (
  <WidgetTab orgId="o1" agentId="a1" agentName="Support" widget={{ ok: true, data }} />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);

describe("widget tab controls", () => {
  it("shows a reader that there is no widget, without the set-up button", () => {
    render(intl(<AsMember codes={["widget.read"]}>{tab(null)}</AsMember>));
    expect(screen.getByText(messages.widget.emptyTitle)).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.widget.emptyAction })).toBeNull();
  });

  it("offers set-up with widget.create", () => {
    render(intl(<AsMember codes={["widget.create"]}>{tab(null)}</AsMember>));
    expect(screen.getByRole("button", { name: messages.widget.emptyAction })).toBeVisible();
  });

  it("gives a reader the widget with no rotate, no delete and no visitors", () => {
    render(intl(<AsMember codes={["widget.read"]}>{tab(widget)}</AsMember>));
    expect(screen.queryByRole("button", { name: messages.widget.rotate })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.widget.delete })).toBeNull();
    expect(screen.queryByText(messages.widget.visitors.title)).toBeNull();
  });

  it("gives content_editor rotate (widget.update) but no delete or visitor list", () => {
    render(intl(<AsMember codes={presetSet("content_editor")}>{tab(widget)}</AsMember>));
    expect(screen.getByRole("button", { name: messages.widget.rotate })).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.widget.delete })).toBeNull();
  });

  it("keeps everything for the platform admin", () => {
    render(intl(<AsAdmin>{tab(widget)}</AsAdmin>));
    expect(screen.getByRole("button", { name: messages.widget.rotate })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.widget.delete })).toBeVisible();
    expect(screen.getByText(messages.widget.visitors.title)).toBeVisible();
  });
});
