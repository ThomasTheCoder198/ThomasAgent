import { mountApp } from "../frame/ui/app";
import type { App, AppDeps } from "../frame/ui/app";

const STAGE_CLASS = "preview-stage";
const DARK_QUERY = /\(prefers-color-scheme:\s*dark\)/g;
// A shadow root has no :root, and the frame's `.tw` is sized to the viewport.
const HOST_RULES = `:host{display:block;height:100%}.${STAGE_CLASS}{height:100%}`;
const FILL_PANEL = ".tw{height:100%}";

/**
 * The frame picks dark from the OS setting; the operator console picks it from its own theme, so the query is pinned to
 * that. `:root` rules (font, colour scheme) move to the shadow host.
 */
export function adaptFrameCss(css: string, dark: boolean): string {
  return (
    HOST_RULES +
    css.replace(/:root/g, ":host").replace(DARK_QUERY, dark ? "all" : "not all") +
    FILL_PANEL
  );
}

/**
 * Draws the real frame UI in a shadow root (so neither stylesheet leaks into the other document) for the operator's
 * Widget preview. The frame reads its config once, so callers remount to apply an edit.
 */
export function mountPreview(host: HTMLElement, css: string, deps: AppDeps, dark: boolean): App {
  const shadow = host.shadowRoot ?? host.attachShadow({ mode: "open" });
  const style = document.createElement("style");
  style.textContent = adaptFrameCss(css, dark);
  const stage = document.createElement("div");
  stage.className = STAGE_CLASS;
  shadow.replaceChildren(style, stage);
  const app = mountApp(stage, deps);
  return {
    dispose() {
      app.dispose();
      shadow.replaceChildren();
    },
  };
}
