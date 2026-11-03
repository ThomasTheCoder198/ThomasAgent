import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { AgentPicker } from "./AgentPicker";

const agents = [
  { id: "a1", name: "Pháp chế", kbName: "Chính sách", kbMissing: false },
  { id: "a2", name: "CSKH", kbName: "FAQ", kbMissing: false },
  { id: "a3", name: "Cũ", kbName: "Đã xoá", kbMissing: true },
];

function setup(list = agents, onChange = vi.fn(), current = agents[0]!) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <AgentPicker agents={list as never} agentId={current.id} onChange={onChange} />
    </NextIntlClientProvider>,
  );
  return { onChange, chip: screen.getByRole("button", { name: `${messages.chat.agent}: ${current.name}` }) };
}

describe("AgentPicker", () => {
  it("opens from the chip and lists each Agent with its KB, the current one checked", async () => {
    const { chip } = setup();
    expect(chip).toHaveAttribute("aria-haspopup", "menu");
    await userEvent.click(chip);
    const items = await screen.findAllByRole("menuitemradio");
    expect(items).toHaveLength(agents.length);
    expect(items[0]).toHaveAttribute("aria-checked", "true");
    expect(items[1]).toHaveAttribute("aria-checked", "false");
    expect(items[1]).toHaveTextContent("FAQ");
    expect(items[2]).toHaveTextContent(messages.chat.kbDeletedShort);
    expect(items[2]).not.toHaveTextContent("Đã xoá");
  });

  it("picks an Agent with the keyboard", async () => {
    const { chip, onChange } = setup();
    chip.focus();
    await userEvent.keyboard("{Enter}");
    await screen.findByRole("menu");
    await userEvent.keyboard("{ArrowDown}{Enter}");
    expect(onChange).toHaveBeenCalledWith("a2");
  });

  it("reopens with focus on the checked Agent, not the first row", async () => {
    const { chip } = setup(agents, vi.fn(), agents[1]);
    chip.focus();
    await userEvent.keyboard("{Enter}");
    const items = await screen.findAllByRole("menuitemradio");
    expect(items[1]).toHaveAttribute("aria-checked", "true");
    await waitFor(() => expect(items[1]).toHaveFocus());
  });

  it("names an unavailable KB in the Agent choice menu", async () => {
    const unavailable = { ...agents[0]!, kbName: "" };
    const { chip } = setup([unavailable, agents[1]!], vi.fn(), unavailable);
    await userEvent.click(chip);

    await screen.findAllByRole("menuitemradio");
    expect(screen.getByText(messages.chat.kbNameUnavailable)).toHaveAttribute(
      "title",
      messages.chat.kbNameUnavailableTitle,
    );
  });

  it("closes on Escape and returns focus to the chip", async () => {
    const { chip } = setup();
    await userEvent.click(chip);
    await screen.findByRole("menu");
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(chip).toHaveFocus();
  });

  it("links to the Agents page for creating another", async () => {
    const { chip } = setup();
    await userEvent.click(chip);
    expect(await screen.findByRole("menuitem", { name: messages.chat.manageAgents })).toHaveAttribute(
      "href",
      "/agents",
    );
  });

  it("is not shown when there is only one agent", () => {
    const { container } = render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <AgentPicker agents={agents.slice(0, 1) as never} agentId="a1" onChange={vi.fn()} />
      </NextIntlClientProvider>,
    );
    expect(container).toBeEmptyDOMElement();
  });
});
