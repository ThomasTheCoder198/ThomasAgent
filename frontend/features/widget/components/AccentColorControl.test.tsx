import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import en from "@/messages/en.json";

import { WIDGET_ACCENT_PATTERN } from "../contract";
import { ACCENT_PRESETS, AccentColorControl } from "./AccentColorControl";

function Harness({ initial = "" }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return (
    <NextIntlClientProvider locale="en" messages={en}>
      <AccentColorControl control={{ id: "accent" }} value={value} onChange={setValue} />
      <output data-testid="state">{value}</output>
    </NextIntlClientProvider>
  );
}

const picker = () => screen.getByLabelText(en.widget.accentPicker) as HTMLInputElement;
const hex = () => screen.getByRole("textbox") as HTMLInputElement;

describe("AccentColorControl", () => {
  it("shows a native colour input, falling back while the text is empty or invalid", () => {
    render(<Harness />);
    expect(picker().type).toBe("color");
    expect(picker().value).toBe(ACCENT_PRESETS[0]);
  });

  it("the picker writes the hex field", () => {
    render(<Harness />);
    fireEvent.change(picker(), { target: { value: "#12ab34" } });
    expect(hex().value).toBe("#12ab34");
    expect(WIDGET_ACCENT_PATTERN.test(hex().value)).toBe(true);
  });

  it("a valid hex typed by hand moves the picker, an invalid one does not", async () => {
    render(<Harness />);
    await userEvent.type(hex(), "#AA00bb");
    expect(picker().value).toBe("#aa00bb");
    await userEvent.clear(hex());
    await userEvent.type(hex(), "#12");
    expect(picker().value).toBe(ACCENT_PRESETS[0]);
    expect(WIDGET_ACCENT_PATTERN.test(hex().value)).toBe(false);
  });

  it("a preset fills both, and is marked pressed", async () => {
    render(<Harness />);
    const preset = ACCENT_PRESETS[2];
    await userEvent.click(
      screen.getByRole("button", { name: en.widget.accentPreset.replace("{color}", preset) }),
    );
    expect(hex().value).toBe(preset);
    expect(picker().value).toBe(preset);
    expect(screen.getByRole("button", { pressed: true })).toBeInTheDocument();
  });
});
