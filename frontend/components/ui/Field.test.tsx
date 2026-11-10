import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Field } from "./Field";
import { Input } from "./Input";

describe("Field required", () => {
  it("draws an aria-hidden asterisk and marks the control aria-required", () => {
    render(
      <Field label="Tên" required>
        {(c) => <Input {...c} />}
      </Field>,
    );
    const input = screen.getByRole("textbox", { name: "Tên" });
    expect(input).toHaveAttribute("aria-required", "true");
    const label = screen.getByText("Tên").closest("label")!;
    expect(label).toHaveAttribute("data-required");
    expect(label.className).toContain("after:content-");
    expect(label).toHaveTextContent(/^Tên$/);
  });

  it("leaves optional fields unmarked", () => {
    render(<Field label="Ghi chú">{(c) => <Input {...c} />}</Field>);
    expect(screen.getByRole("textbox")).not.toHaveAttribute("aria-required");
    expect(screen.getByText("Ghi chú").closest("label")).not.toHaveAttribute("data-required");
  });
});
