import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import messages from "@/messages/en.json";
import { KB_TOOLS } from "../contract";
import { ToolBody } from "../components/StationContent";
import { ToolWidget } from "./ToolWidget";
import { parseWidget } from "./schema";

function widget(ui: unknown) {
  const data = parseWidget(ui);
  if (!data) throw new Error("Invalid test fixture");
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolWidget widget={data} />
    </NextIntlClientProvider>,
  );
}

describe("tool widgets", () => {
  it.each(["demo", KB_TOOLS.search, KB_TOOLS.outline])(
    "uses valid UI before tool-specific summaries for %s",
    (name) => {
      render(
        <NextIntlClientProvider locale="en" messages={messages}>
          <ToolBody
            station={{
              kind: "tool",
              id: "w",
              name,
              title: "Demo",
              line: "app",
              source: "Demo",
              state: "done",
              input: {},
              ownerApproved: false,
              output: { ui: { type: "file", name: "station.csv", url: "https://example.com/a" } },
            }}
          />
        </NextIntlClientProvider>,
      );
      expect(screen.getByRole("link", { name: "station.csv" })).toBeVisible();
    },
  );

  it("shows the omitted card count and preserves a file label when its URL is unsafe", () => {
    widget({ type: "cards", items: Array.from({ length: 53 }, () => ({ title: "Result" })) });
    expect(screen.getAllByRole("listitem")).toHaveLength(50);
    expect(screen.getByText("+3 more items")).toBeVisible();
    widget({ type: "file", name: "unsafe.csv", url: "javascript:alert(1)" });
    expect(screen.getByText("unsafe.csv")).toBeVisible();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it.each([0, Number.MAX_VALUE, -Number.MAX_VALUE])("keeps a single-point chart finite at %s", (value) => {
    const { container } = widget({
      type: "chart",
      kind: "line",
      x: ["Only"],
      series: [{ name: "Value", values: [value] }],
    });
    expect(container.querySelector("circle")).toBeInTheDocument();
    expect(container.innerHTML).not.toMatch(/NaN|Infinity/);
  });

  it("renders a scrollable named table and escapes cells", () => {
    const { container } = widget({
      type: "table",
      columns: [{ key: "v", label: "Value" }],
      rows: Array.from({ length: 202 }, () => ({ v: "<script>alert(1)</script>" })),
    });
    expect(screen.getByRole("region", { name: "Tool result table" })).toHaveAttribute("tabindex", "0");
    expect(screen.getAllByRole("row")).toHaveLength(201);
    expect(screen.getByText("+2 more rows")).toBeVisible();
    expect(container.querySelector("script")).toBeNull();
  });

  it("reads only own row keys so inherited members never render", () => {
    const { container } = widget({
      type: "table",
      columns: [
        { key: "constructor", label: "C" },
        { key: "toString", label: "T" },
      ],
      rows: [{}],
    });
    expect(container.textContent).not.toMatch(/function|native code/);
  });

  it("renders safe cards, lazy private images and dropped unsafe links", () => {
    widget({
      type: "cards",
      items: [
        {
          title: "Safe",
          subtitle: "Details",
          url: "https://example.com",
          image: "https://example.com/a.png",
        },
        { title: "<script>bad</script>", url: "javascript:alert(1)", image: "data:image/svg+xml,bad" },
      ],
    });
    expect(screen.getByRole("link", { name: "Safe" })).toHaveAttribute("rel", "noopener noreferrer nofollow");
    expect(screen.getByRole("link")).toHaveAttribute("target", "_blank");
    expect(screen.getByRole("img")).toHaveAttribute("loading", "lazy");
    expect(screen.getByRole("img")).toHaveAttribute("referrerpolicy", "no-referrer");
    expect(screen.getByText("<script>bad</script>")).toBeVisible();
  });

  it("renders file facts with or without a safe link", () => {
    widget({
      type: "file",
      name: "report.csv",
      url: "https://example.com/a",
      mimeType: "text/csv",
      sizeBytes: 1024,
    });
    expect(screen.getByRole("link", { name: "report.csv" })).toHaveAttribute("href", "https://example.com/a");
    expect(screen.getByText(/1,024/)).toBeVisible();
  });

  it.each(["bar", "line"])("renders a %s chart with accessible data including negative values", (kind) => {
    const { container } = widget({
      type: "chart",
      kind,
      x: ["Jan", "Feb"],
      series: [{ name: "Revenue", values: [-2, 4] }],
    });
    expect(screen.getByRole("table", { name: "Chart data" })).toBeInTheDocument();
    expect(screen.getByText("Revenue")).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "-2" })).toBeInTheDocument();
    expect(container.querySelector("svg")).toBeInTheDocument();
    expect(container.innerHTML).not.toMatch(/NaN|Infinity/);
  });

  it.each(["connect", "unknown", "table"])("keeps the generic summary for invalid %s UI", (type) => {
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ToolBody
          station={{
            kind: "tool",
            id: "w",
            name: "demo",
            title: "Demo",
            line: "app",
            source: "Demo",
            state: "done",
            input: {},
            ownerApproved: false,
            output: { summary: "Generic result", url: "javascript:alert(1)", ui: { type } },
          }}
        />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText("Generic result")).toBeVisible();
    expect(screen.queryByRole("link")).toBeNull();
  });
});
