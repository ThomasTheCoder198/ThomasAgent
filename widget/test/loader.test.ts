import { afterEach, describe, expect, it, vi } from "vitest";
import type { Window as HappyWindow } from "happy-dom";
import { installLoader } from "../src/loader";

// Supply a synthetic frame page locally, so message tests use a real frame window without network I/O.
const settings = (window as unknown as HappyWindow).happyDOM.settings;
settings.enableIframePageLoading = true;
settings.fetch.interceptor = {
  beforeAsyncRequest: async ({ window: target }) =>
    new target.Response("<!doctype html><title>Test frame</title>", {
      headers: { "Content-Type": "text/html" },
    }),
};

const cleanups: (() => void)[] = [];

function mount(key = "wk_test") {
  const script = document.createElement("script");
  script.src = "https://widget.example/widget/loader.js";
  script.dataset.widgetKey = key;
  document.body.append(script);
  const cleanup = installLoader(script);
  cleanups.push(cleanup);
  return script;
}

function button() {
  return document.querySelector<HTMLButtonElement>("button")!;
}

function frame() {
  return document.querySelector<HTMLIFrameElement>("iframe")!;
}

function message(
  origin: string,
  type: unknown,
  source: MessageEventSource | null = frame().contentWindow,
) {
  window.dispatchEvent(new MessageEvent("message", { origin, source, data: { type } }));
}

afterEach(() => {
  for (const cleanup of cleanups.splice(0)) cleanup();
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

describe("loader", () => {
  it("injects one iframe with the script origin, encoded key and parent origin", () => {
    const script = mount("wk_/test?x");
    installLoader(script);
    expect(document.querySelectorAll("iframe")).toHaveLength(1);
    const url = new URL(frame().src);
    expect(url.origin).toBe("https://widget.example");
    expect(url.pathname).toBe("/widget/v1/frames/wk_%2Ftest%3Fx");
    expect(url.searchParams.get("parentOrigin")).toBe("https://host.example");
    expect(frame().title).toBeTruthy();
    expect(frame().getAttribute("allow")).toBe("clipboard-write");
    expect(frame().hasAttribute("sandbox")).toBe(false);
    expect(frame().contentWindow).not.toBeNull();
    expect(document.querySelector("style")).toBeNull();
    expect(frame().hidden).toBe(true);
  });

  it("toggles open and closed without creating another frame", () => {
    mount();
    button().click();
    expect(frame().hidden).toBe(false);
    expect(button().getAttribute("aria-expanded")).toBe("true");
    button().click();
    expect(frame().hidden).toBe(true);
    expect(document.querySelectorAll("iframe")).toHaveLength(1);
  });

  it("ignores close and unread messages from other origins and other windows", () => {
    mount();
    button().click();
    message("https://evil.example", "thomas-widget:close");
    message("https://widget.example", "thomas-widget:close", window);
    message("https://widget.example", "thomas-widget:close", null);
    expect(frame().hidden).toBe(false);
    button().click();
    message("https://evil.example", "thomas-widget:unread");
    expect(button().textContent).toBe("Chat");
  });

  it("accepts close and unread only from its own frame and clears unread on open", () => {
    mount();
    message("https://widget.example", "thomas-widget:unread");
    expect(button().textContent).toContain("•");
    button().click();
    expect(button().textContent).toBe("Chat");
    message("https://widget.example", "thomas-widget:close");
    expect(frame().hidden).toBe(true);
    expect(document.activeElement).toBe(button());
  });

  it("ignores malformed messages", () => {
    mount();
    button().click();
    for (const data of [null, "thomas-widget:close", {}, { type: "other" }]) {
      window.dispatchEvent(
        new MessageEvent("message", {
          origin: "https://widget.example",
          source: frame().contentWindow,
          data,
        }),
      );
    }
    expect(frame().hidden).toBe(false);
  });

  it("does not mount a script without a key", () => {
    mount("");
    expect(document.querySelector("iframe")).toBeNull();
    expect(document.querySelector("button")).toBeNull();
  });

  it("shortens transitions when reduced motion is requested", () => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    Object.defineProperty(media, "matches", { value: true, configurable: true });
    vi.spyOn(window, "matchMedia").mockReturnValue(media);
    mount();
    expect(button().style.transition).toBe("background-color 90ms");
    Object.defineProperty(media, "matches", { value: false });
    media.dispatchEvent(new Event("change"));
    expect(button().style.transition).toBe("background-color 150ms");
  });

  it("removes injected elements and listeners on cleanup", () => {
    mount();
    const remove = vi.spyOn(window, "removeEventListener");
    cleanups.pop()!();
    expect(document.querySelector("iframe")).toBeNull();
    expect(document.querySelector("button")).toBeNull();
    expect(remove).toHaveBeenCalledWith("message", expect.any(Function));
  });
});
