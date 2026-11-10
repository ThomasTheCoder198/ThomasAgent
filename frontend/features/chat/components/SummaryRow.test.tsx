import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { expect, it, vi } from "vitest";

import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import type { Station, ToolStation } from "../run-view";
import { SummaryRow } from "./SummaryRow";

vi.mock("./MiniLine", () => ({ MiniLine: () => null }));

const reasoning: Station = { kind: "reasoning", id: "r", text: "", live: false, durationMs: 1000 };
const tool = (n: number): ToolStation => ({
  kind: "tool",
  id: `t${n}`,
  name: "x",
  title: "x",
  line: "app",
  source: "x",
  state: "done",
  input: {},
  durationMs: 1000,
  ownerApproved: false,
});

function setup(locale: "en" | "vi", stations: Station[]) {
  render(
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : vi_}>
      <SummaryRow stations={stations} expanded={false} onToggle={() => undefined} controls="c" />
    </NextIntlClientProvider>,
  );
  return screen.getByRole("button");
}
const calls = (n: number) => Array.from({ length: n }, (_, i) => tool(i));

it.each([
  ["en", [reasoning], "Thought", "Thought"],
  ["en", [reasoning, ...calls(1)], "Thought · 1 tool call", "Thought · 1 call"],
  ["en", [reasoning, ...calls(10)], "Thought · 10 tool calls", "Thought · 10 calls"],
  ["en", calls(10), "10 tool calls", "10 calls"],
  ["vi", [reasoning], "Đã suy nghĩ", "Suy nghĩ"],
  ["vi", [reasoning, ...calls(10)], "Đã suy nghĩ · 10 lần gọi công cụ", "Suy nghĩ · 10 lần gọi"],
  ["vi", calls(10), "10 lần gọi công cụ", "10 lần gọi"],
] as const)("%s summary with %j", (locale, stations, long, short) => {
  const button = setup(locale, [...stations]);
  expect(button.getAttribute("aria-label")).toContain(long);
  expect(screen.getAllByText(long).length).toBeGreaterThan(0);
  expect(screen.getAllByText(short).length).toBeGreaterThan(0);
});

it("keeps the short mobile label whole: the label never shrinks, the decorative strip gives way", () => {
  const button = setup("vi", [reasoning, ...calls(4)]);
  expect(screen.getByText("Suy nghĩ · 4 lần gọi")).toHaveClass("shrink-0");
  expect(button).toBeTruthy();
});
