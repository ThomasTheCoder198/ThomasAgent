import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { useEffect, useState } from "react";
import { describe, expect, it } from "vitest";

import messages from "@/messages/en.json";
import { PERMISSION_CODES, PRESETS, type PermissionCode } from "@/lib/permissions/catalog.gen";
import { normalize } from "@/lib/permissions/set";

import { shown, type Chosen, type Held } from "./matrix";
import { PermissionMatrix } from "./PermissionMatrix";

const latest: { current: Chosen } = { current: new Set() };

function Harness({ held, start = [] }: { held: Held; start?: PermissionCode[] }) {
  const [value, setValue] = useState<Chosen>(new Set(start));
  useEffect(() => {
    latest.current = value;
  });
  return <PermissionMatrix value={value} onChange={setValue} held={held} />;
}

const mount = (held: Held, start?: PermissionCode[]) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Harness held={held} start={start} />
    </NextIntlClientProvider>,
  );

const cell = (group: string, action: string) => screen.getByRole("checkbox", { name: `${group}: ${action}` });

describe("PermissionMatrix", () => {
  it("auto-ticks the read and what the action requires, and locks those cells", async () => {
    mount(null);
    await userEvent.click(cell("Agents", "Edit"));
    expect(cell("Agents", "View")).toBeChecked();
    expect(cell("Knowledge bases", "View")).toBeChecked();
    expect(cell("Tools", "View")).toBeChecked();
    expect(cell("Agents", "View")).toHaveAttribute("aria-disabled", "true");
    expect(cell("Agents", "Edit")).not.toHaveAttribute("aria-disabled");
    // A click on a locked cell changes nothing.
    await userEvent.click(cell("Agents", "View"));
    expect(cell("Agents", "View")).toBeChecked();
    // Unticking the action frees them again.
    await userEvent.click(cell("Agents", "Edit"));
    expect(cell("Agents", "View")).not.toBeChecked();
    expect(cell("Tools", "View")).not.toBeChecked();
  });

  it("renders one checkbox per code of the catalog and a dash for the other cells", () => {
    mount(null);
    expect(screen.getAllByRole("checkbox")).toHaveLength(PERMISSION_CODES.length);
  });

  it.each(PRESETS)("preset $key fills exactly its codes", async (preset) => {
    mount(null);
    await userEvent.click(screen.getByRole("button", { name: preset.label.en }));
    expect([...latest.current].sort()).toEqual(normalize(preset.permissions));
    const ticked = screen
      .getAllByRole("checkbox")
      .filter((box) => box.getAttribute("aria-checked") === "true");
    expect(ticked).toHaveLength(shown(latest.current).size);
    expect(screen.getByRole("button", { name: preset.label.en })).toHaveAttribute("aria-pressed", "true");
  });

  it("locks a delegated actor out of codes they lack, and out of presets that exceed their set", async () => {
    const held = new Set(normalize(["members.update", "chat.use", "conversations.read"]));
    mount(held);
    const tools = cell("Tools", "Create");
    expect(tools).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(tools);
    expect(tools).not.toBeChecked();
    expect(latest.current.size).toBe(0);
    // What they do hold can be ticked.
    await userEvent.click(cell("Chat with agents", "Use"));
    expect(cell("Chat with agents", "Use")).toBeChecked();
    // chat_only fits inside their set; the wider presets do not.
    expect(screen.getByRole("button", { name: "Chat only" })).not.toHaveAttribute("aria-disabled");
    const wide = screen.getByRole("button", { name: "Content editor" });
    expect(wide).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(wide);
    expect(latest.current.has("knowledge_bases.update")).toBe(false);
  });

  it("keeps every cell reachable by keyboard, locked ones included", async () => {
    mount(new Set(normalize(["chat.use"])));
    const locked = cell("Tools", "View");
    locked.focus();
    expect(locked).toHaveFocus();
  });

  it("shows an existing member's set, with implied cells locked", () => {
    mount(null, normalize(["agents.update"]) as PermissionCode[]);
    expect(cell("Agents", "Edit")).toBeChecked();
    expect(cell("Agents", "View")).toHaveAttribute("aria-disabled", "true");
  });
});
