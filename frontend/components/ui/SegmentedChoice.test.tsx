import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

const pillProps: Array<Record<string, unknown>> = [];
vi.mock("motion/react", () => ({
  motion: {
    span: (props: Record<string, unknown>) => {
      pillProps.push(props);
      return <span aria-hidden data-testid="pill" className={props.className as string} />;
    },
  },
}));

import { SegmentedChoice } from "./SegmentedChoice";

const options = [
  { value: "a", label: "Một" },
  { value: "b", label: "Hai" },
  { value: "c", label: "Ba" },
] as const;

function Harness() {
  const [value, setValue] = useState<"a" | "b" | "c">("a");
  return <SegmentedChoice legend="Chọn" value={value} options={options} onChange={setValue} />;
}

describe("SegmentedChoice", () => {
  it("selects with a click and never clears itself by pressing the chosen segment again", async () => {
    render(<Harness />);
    await userEvent.click(screen.getByRole("radio", { name: "Hai" }));
    expect(screen.getByRole("radio", { name: "Hai" })).toBeChecked();
    await userEvent.click(screen.getByRole("radio", { name: "Hai" }));
    expect(screen.getByRole("radio", { name: "Hai" })).toBeChecked();
  });

  it("moves with the arrow keys", async () => {
    render(<Harness />);
    await userEvent.tab();
    await userEvent.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "Hai" })).toHaveFocus();
  });

  it("never truncates a segment label: segments size to their text", () => {
    render(<Harness />);
    const item = screen.getByRole("radio", { name: "Hai" });
    expect(item.className).toContain("shrink-0");
    expect(item.className).not.toContain("truncate");
    expect(item.querySelector(".truncate")).toBeNull();
  });

  it("draws the selected pill as a fill with no border of its own", () => {
    render(<Harness />);
    const pill = screen.getByTestId("pill");
    expect(pill.className).not.toContain("border");
  });

  it("re-measures the pill only when its own group's value changes, not when a sibling resizes it", async () => {
    pillProps.length = 0;
    render(<Harness />);
    expect(pillProps.at(-1)?.layoutDependency).toBe("a");
    await userEvent.click(screen.getByRole("radio", { name: "Hai" }));
    expect(pillProps.at(-1)?.layoutDependency).toBe("b");
  });
});
