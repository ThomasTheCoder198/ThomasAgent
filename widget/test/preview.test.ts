import { describe, expect, it, vi } from "vitest";

import { adaptFrameCss, mountPreview } from "../src/preview/mount";
import type { ChatClient } from "../src/frame/client/chat-client";

const CSS = `:root{color-scheme:light dark}.tw{height:100dvh}@media (prefers-color-scheme: dark){.tw{--bg:#000}}@media (prefers-color-scheme: dark){.tw .x{color:#fff}}`;

describe("adaptFrameCss", () => {
  it("scopes the document-level rules to the shadow host and fills the panel", () => {
    const css = adaptFrameCss(CSS, false);
    expect(css).toContain(":host{color-scheme:light dark}");
    expect(css).not.toContain(":root");
    expect(css.endsWith(".tw{height:100%}")).toBe(true);
  });

  it("follows the console theme, not the OS", () => {
    expect(adaptFrameCss(CSS, true)).not.toContain("prefers-color-scheme");
    expect(adaptFrameCss(CSS, true).match(/@media all/g)).toHaveLength(2);
    expect(adaptFrameCss(CSS, false).match(/@media not all/g)).toHaveLength(2);
  });
});

const client: ChatClient = {
  state: { messages: [], status: "ready", requiresIdentity: false },
  send: async () => {},
  stop: async () => {},
  load: async () => {},
  reset: () => {},
  onChange(listener) {
    listener(this.state);
    return () => {};
  },
};

describe("mountPreview", () => {
  it("renders the frame into a shadow root and removes it on dispose", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const app = mountPreview(
      host,
      ".tw{}",
      {
        client,
        config: {
          agentName: "Bot",
          greeting: "Hi there",
          accentColor: null,
          locale: "en",
          identityForm: "off",
          citationVisibility: "snippet",
        },
        locale: "en",
        needsIdentity: false,
        services: {
          saveIdentity: vi.fn(),
          eraseVisitor: vi.fn(),
          loadPreview: vi.fn(),
          close: vi.fn(),
          unread: vi.fn(),
        },
      },
      false,
    );
    expect(host.shadowRoot?.textContent).toContain("Hi there");
    expect(document.body.querySelector(".tw")).toBeNull();
    app.dispose();
    expect(host.shadowRoot?.childElementCount).toBe(0);
  });
});
