import { act, fireEvent, renderHook, screen, render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { useToolSourceNavigation } from "./useToolSourceNavigation";

const { push } = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push }) }));
it("requires confirmation before leaving a dirty tools tab, with cancel preserving the draft", async () => {
  const leave = vi.fn();
  function Surface() {
    const guard = useToolSourceNavigation();
    return (
      <>
        <button onClick={() => guard.onStateChange(true, false)}>Edit</button>
        <button onClick={() => guard.navigate(leave)}>Leave</button>
        {guard.dialog}
      </>
    );
  }
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Surface />
    </NextIntlClientProvider>,
  );
  await userEvent.click(screen.getByText("Edit"));
  await userEvent.click(screen.getByText("Leave"));
  await userEvent.click(screen.getByRole("button", { name: "Keep editing" }));
  expect(leave).not.toHaveBeenCalled();
  await userEvent.click(screen.getByText("Leave"));
  await userEvent.click(screen.getByRole("button", { name: "Discard and leave" }));
  expect(leave).toHaveBeenCalledTimes(1);
});
it("blocks unloading while saving and removes the listener on unmount", () => {
  const { result, unmount } = renderHook(() => useToolSourceNavigation(), {
    wrapper: ({ children }) => (
      <NextIntlClientProvider locale="en" messages={messages}>
        {children}
      </NextIntlClientProvider>
    ),
  });
  act(() => result.current.onStateChange(true, true));
  const event = new Event("beforeunload", { cancelable: true });
  fireEvent(window, event);
  expect(event.defaultPrevented).toBe(true);
  const leave = vi.fn();
  act(() => result.current.navigate(leave));
  expect(leave).not.toHaveBeenCalled();
  unmount();
  const after = new Event("beforeunload", { cancelable: true });
  fireEvent(window, after);
  expect(after.defaultPrevented).toBe(false);
});

function LinkSurface({ dirty }: { dirty: boolean }) {
  const guard = useToolSourceNavigation();
  return (
    <>
      <button onClick={() => guard.onStateChange(dirty, false)}>Mark</button>
      <a href="/elsewhere">Inside</a>
      <a href="https://example.com/away">Outside</a>
      {guard.dialog}
    </>
  );
}

function renderLinks(dirty: boolean) {
  push.mockClear();
  // jsdom cannot navigate; this bubble listener swallows the default action after the guard had its turn.
  const swallow = (event: Event) => event.preventDefault();
  document.addEventListener("click", swallow);
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <LinkSurface dirty={dirty} />
    </NextIntlClientProvider>,
  );
  return () => document.removeEventListener("click", swallow);
}

it("asks before a same-origin link leaves a dirty draft, and follows it only after confirmation", async () => {
  const stop = renderLinks(true);
  await userEvent.click(screen.getByText("Mark"));
  await userEvent.click(screen.getByText("Inside"));
  expect(push).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Keep editing" }));
  expect(push).not.toHaveBeenCalled();
  await userEvent.click(screen.getByText("Inside"));
  await userEvent.click(screen.getByRole("button", { name: "Discard and leave" }));
  expect(push).toHaveBeenCalledWith(`${location.origin}/elsewhere`);
  stop();
});

it("leaves external links, modified clicks and clean drafts alone", async () => {
  const stop = renderLinks(true);
  await userEvent.click(screen.getByText("Mark"));
  await userEvent.click(screen.getByText("Outside"));
  fireEvent.click(screen.getByText("Inside"), { ctrlKey: true });
  expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  expect(push).not.toHaveBeenCalled();
  stop();
});

it("does not intercept links when nothing is unsaved", async () => {
  const stop = renderLinks(false);
  await userEvent.click(screen.getByText("Mark"));
  await userEvent.click(screen.getByText("Inside"));
  expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  stop();
});
