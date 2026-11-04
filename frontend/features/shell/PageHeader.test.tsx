import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { PageHeader } from "./PageHeader";

describe("PageHeader", () => {
  it("clamps a 120-character title to two lines and keeps the full title in the tooltip", () => {
    const title = "T".repeat(120);
    render(<PageHeader title={title} />);
    const heading = screen.getByRole("heading", { name: title });
    expect(heading.className).toMatch(/line-clamp-2/);
    expect(heading.className).toMatch(/break-words/);
    expect(heading).toHaveAttribute("title", title);
  });
});
