import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { useWindowDrop } from "./useWindowDrop";

function dragEvent(type: string, files: File[] = []) {
  const event = new Event(type, { bubbles: true, cancelable: true }) as DragEvent;
  Object.defineProperty(event, "dataTransfer", { value: { types: ["Files"], files } });
  return event;
}

describe("useWindowDrop", () => {
  it("lights up while a file is dragged over the page and hands the dropped files over", () => {
    const onFiles = vi.fn();
    const { result } = renderHook(() => useWindowDrop(onFiles));
    act(() => void window.dispatchEvent(dragEvent("dragenter")));
    expect(result.current).toBe(true);
    const file = new File(["a"], "a.pdf");
    const drop = dragEvent("drop", [file]);
    act(() => void window.dispatchEvent(drop));
    expect(result.current).toBe(false);
    expect(drop.defaultPrevented).toBe(true);
    expect(onFiles).toHaveBeenCalledWith([file]);
  });

  it("Escape clears the highlight", () => {
    const { result } = renderHook(() => useWindowDrop(vi.fn()));
    act(() => void window.dispatchEvent(dragEvent("dragenter")));
    act(() => void window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })));
    expect(result.current).toBe(false);
  });

  // A drop the page ignores would make the browser open the file in place of the chat.
  it("when disabled, still reports the drag (the target says why) and swallows the drop without queueing", () => {
    const onFiles = vi.fn();
    const { result } = renderHook(() => useWindowDrop(onFiles, { enabled: false }));
    act(() => void window.dispatchEvent(dragEvent("dragenter")));
    expect(result.current).toBe(true);
    const drop = dragEvent("drop", [new File(["a"], "a.pdf")]);
    act(() => void window.dispatchEvent(drop));
    expect(drop.defaultPrevented).toBe(true);
    expect(onFiles).not.toHaveBeenCalled();
  });
});
