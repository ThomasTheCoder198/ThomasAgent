const CLOSE_MESSAGE = "thomas-widget:close";
const UNREAD_MESSAGE = "thomas-widget:unread";
export const CHAT_LABEL = "Chat";
const UNREAD_LABEL = "Chat •";
const FRAME_TITLE = "ThomasAgent chat";
const REDUCED_MOTION = "(prefers-reduced-motion: reduce)";
export const BUBBLE_STYLE = {
  position: "fixed",
  right: "16px",
  bottom: "16px",
  minWidth: "56px",
  minHeight: "56px",
  padding: "12px 16px",
  border: "1px solid #1D1A15",
  borderRadius: "9999px",
  background: "#5558E6",
  color: "#FFFFFF",
  font: "600 16px system-ui, sans-serif",
  cursor: "pointer",
  zIndex: "2147483647",
  boxSizing: "border-box",
} as const;
export const FRAME_STYLE = {
  position: "fixed",
  right: "16px",
  bottom: "88px",
  width: "min(400px, calc(100vw - 32px))",
  height: "min(640px, calc(100dvh - 112px))",
  border: "1px solid #1D1A15",
  borderRadius: "14px",
  background: "#FFFDF8",
  zIndex: "2147483647",
  boxSizing: "border-box",
} as const;

function createBubble(): HTMLButtonElement {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = CHAT_LABEL;
  button.setAttribute("aria-label", "Open chat");
  button.setAttribute("aria-expanded", "false");
  Object.assign(button.style, BUBBLE_STYLE);
  return button;
}

function createFrame(origin: string, key: string): HTMLIFrameElement {
  const frame = document.createElement("iframe");
  const url = new URL(`/widget/v1/frames/${encodeURIComponent(key)}`, origin);
  url.searchParams.set("parentOrigin", location.origin);
  frame.src = url.href;
  frame.title = FRAME_TITLE;
  frame.allow = "clipboard-write";
  frame.referrerPolicy = "no-referrer";
  Object.assign(frame.style, FRAME_STYLE);
  return frame;
}

function watchMotion(button: HTMLButtonElement): () => void {
  const motion = window.matchMedia(REDUCED_MOTION);
  const updateMotion = () => {
    button.style.transition = motion.matches ? "background-color 90ms" : "background-color 150ms";
  };
  updateMotion();
  motion.addEventListener("change", updateMotion);
  return () => motion.removeEventListener("change", updateMotion);
}

export function installLoader(script: HTMLScriptElement): () => void {
  const key = script.dataset.widgetKey;
  if (!key || !script.src) return () => {};
  const existing = Array.from(document.querySelectorAll<HTMLElement>("[data-thomas-widget]"));
  if (existing.some((element) => element.dataset.thomasWidget === key)) return () => {};

  const origin = new URL(script.src).origin;
  const container = document.createElement("div");
  container.dataset.thomasWidget = key;
  const button = createBubble();
  const frame = createFrame(origin, key);

  const setOpen = (open: boolean) => {
    frame.hidden = !open;
    frame.style.display = open ? "block" : "none";
    button.setAttribute("aria-expanded", String(open));
    button.setAttribute("aria-label", open ? "Close chat" : "Open chat");
    button.textContent = CHAT_LABEL;
  };
  setOpen(false);
  const toggle = () => setOpen(frame.hidden === true);
  const receive = (event: MessageEvent<unknown>) => {
    if (event.origin !== origin || event.source !== frame.contentWindow) return;
    if (!event.data || typeof event.data !== "object" || !("type" in event.data)) return;
    if (event.data.type === CLOSE_MESSAGE) {
      setOpen(false);
      button.focus();
    } else if (event.data.type === UNREAD_MESSAGE && frame.hidden) {
      button.textContent = UNREAD_LABEL;
      button.setAttribute("aria-label", "Open chat, unread messages");
    }
  };
  const stopMotion = watchMotion(button);
  button.addEventListener("click", toggle);
  window.addEventListener("message", receive);
  container.append(frame, button);
  document.body.append(container);
  return () => {
    stopMotion();
    button.removeEventListener("click", toggle);
    window.removeEventListener("message", receive);
    container.remove();
  };
}

// Capture currentScript synchronously: it is null in a DOMContentLoaded callback.
const script = document.currentScript;
if (script instanceof HTMLScriptElement) {
  if (document.body) installLoader(script);
  else document.addEventListener("DOMContentLoaded", () => installLoader(script), { once: true });
}
