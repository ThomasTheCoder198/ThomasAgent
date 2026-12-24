import type { Locale } from "../client/api";
import type { ChatClient, ChatMessage, ChatState } from "../client/chat-client";
import { strings } from "../i18n";
import type { Strings } from "../i18n";
import type { VisitorIdentityInput, WidgetConfigPublic } from "../../types";
import { renderAnswer, sectionName, sourcesOf } from "./citations";
import type { Source } from "./citations";
import { errorMessage } from "../client/api";
import { STORAGE_PREFIX } from "../client/session";

export const MESSAGE_MAX_CHARS = 8000;
const COUNTER_SHOW_RATIO = 0.9;
const PREVIEW_CONTEXT_BLOCKS = 20;
const SCROLL_STICK_PX = 80;
const HEX_COLOR = /^#[0-9a-f]{6}$/i;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const SKIP_KEY = `${STORAGE_PREFIX}identity-skipped`;
// Core's limits on a visitor identity (contracts VisitorIdentityInput).
const NAME_MAX_CHARS = "100";
const EMAIL_MAX_CHARS = "254";
const LUMA_DARK_TEXT = 150;
const HEX_RADIX = 16;
// ITU-R BT.601 luma weights, in thousandths.
const LUMA = { r: 299, g: 587, b: 114, scale: 1000 };

export interface PreviewData {
  blocks: Array<{ blockId: string; text: string }>;
}
/** What the frame needs from the outside world; main.ts wires these to the API and the parent window. */
export interface FrameServices {
  saveIdentity(input: VisitorIdentityInput): Promise<void>;
  eraseVisitor(): Promise<void>;
  loadPreview(conversationId: string, n: number): Promise<PreviewData>;
  close(): void;
  unread(): void;
}
export interface AppDeps {
  client: ChatClient;
  config: WidgetConfigPublic;
  locale: Locale;
  services: FrameServices;
  /** The session says this visitor still owes an identity (required or optional widgets). */
  needsIdentity: boolean;
}
export interface App {
  dispose(): void;
}

type Attrs = Record<string, string>;
function h<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs: Attrs = {},
  ...children: Array<Node | string>
): HTMLElementTagNameMap[K] {
  const element = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) element.setAttribute(name, value);
  element.append(...children);
  return element;
}
const button = (label: string, action: string, extra: Attrs = {}) =>
  h("button", { type: "button", "data-action": action, ...extra }, label);

function onAccent(hex: string): string {
  const [r = 0, g = 0, b = 0] = (hex.slice(1).match(/../g) ?? []).map((pair) =>
    parseInt(pair, HEX_RADIX),
  );
  const luma = (r * LUMA.r + g * LUMA.g + b * LUMA.b) / LUMA.scale;
  return luma > LUMA_DARK_TEXT ? "#101014" : "#ffffff";
}

function textOf(message: ChatMessage): string {
  return message.parts
    .filter((part) => part.type === "text")
    .map((part) => String(part.text))
    .join("");
}

class FrameApp implements App {
  private state: ChatState;
  private readonly t: Strings;
  private readonly list = h("div", { class: "msgs", role: "log", "aria-live": "polite" });
  private readonly banner = h("div", { class: "banner", role: "alert", hidden: "" });
  private readonly status = h("div", { class: "status", "data-status": "", "aria-live": "polite" });
  private readonly overlay = h("div", { class: "overlay" });
  private readonly menu = h("div", { class: "menu", role: "menu", hidden: "" });
  private readonly body = h("div", { class: "body" });
  private readonly box = h("textarea", { rows: "1", "aria-label": "" });
  private readonly counter = h("span", { class: "counter", "data-counter": "" });
  private readonly submit = h("button", { type: "button", class: "send" });
  private readonly rows = new Map<string, { el: HTMLElement; sig: string }>();
  private readonly unsubscribe: () => void;
  private opener?: HTMLElement;
  private identityOpen: boolean;
  private skipped = false;
  private identified = false;
  private previousStatus: ChatState["status"] = "ready";
  private pendingText = "";

  constructor(
    private readonly root: HTMLElement,
    private readonly deps: AppDeps,
  ) {
    this.t = strings(deps.locale);
    this.state = deps.client.state;
    this.identityOpen = deps.needsIdentity;
    try {
      this.skipped = sessionStorage.getItem(SKIP_KEY) === "1";
    } catch {
      /* storage blocked: the form simply reappears next load */
    }
    this.build();
    this.unsubscribe = deps.client.onChange((state) => {
      this.state = state;
      this.render();
    });
  }

  dispose(): void {
    this.unsubscribe();
    this.root.replaceChildren();
  }

  private build(): void {
    const { config } = this.deps;
    const root = this.root;
    root.classList.add("tw");
    root.lang = this.deps.locale;
    if (config.accentColor && HEX_COLOR.test(config.accentColor)) {
      root.style.setProperty("--accent", config.accentColor);
      root.style.setProperty("--on-accent", onAccent(config.accentColor));
    }
    const menuButton = button("⋯", "menu", {
      class: "ib",
      "aria-label": this.t.menu,
      "aria-haspopup": "menu",
    });
    const closeButton = button("✕", "close", { class: "ib", "aria-label": this.t.close });
    this.menu.append(
      button(this.t.newChat, "new", { role: "menuitem" }),
      button(this.t.erase, "erase", { role: "menuitem" }),
    );
    this.box.setAttribute("aria-label", this.t.placeholder);
    this.box.setAttribute("placeholder", this.t.placeholder);
    this.submit.dataset.action = "send";
    const composer = h(
      "footer",
      {},
      h("div", { class: "in" }, this.box, this.submit),
      this.counter,
    );
    this.body.append(this.list);
    root.replaceChildren(
      h("header", {}, h("b", {}, config.agentName), menuButton, closeButton),
      this.menu,
      this.body,
      this.banner,
      this.status,
      composer,
      this.overlay,
    );
    root.addEventListener("click", (event) => this.onClick(event));
    root.addEventListener("keydown", (event) => this.onKey(event));
    this.box.addEventListener("input", () => this.updateComposer());
  }

  // ---- events
  private onClick(event: Event): void {
    const target = (event.target as Element).closest<HTMLElement>("[data-action],.pill");
    if (!target) {
      if (!this.menu.hidden) this.menu.hidden = true;
      return;
    }
    if (target.classList.contains("pill")) return this.openSource(target);
    const action = target.dataset.action;
    this.menu.hidden = true;
    switch (action) {
      case "menu":
        this.menu.hidden = false;
        (this.menu.firstElementChild as HTMLElement | null)?.focus();
        break;
      case "close":
        this.deps.services.close();
        break;
      case "new":
        this.deps.client.reset();
        break;
      case "send":
        this.sendBox();
        break;
      case "stop":
        void this.deps.client.stop();
        break;
      case "erase":
        this.opener = this.root.querySelector<HTMLElement>("[data-action=menu]") ?? undefined;
        this.openErase();
        break;
      case "erase-confirm":
        void this.confirmErase();
        break;
      case "erase-cancel":
      case "sheet-close":
        this.closeOverlay();
        break;
      case "skip-identity":
        this.skipIdentity();
        break;
      case "viewer":
        void this.openViewer(target);
        break;
    }
  }

  private onKey(event: KeyboardEvent): void {
    if (event.key === "Escape") {
      if (this.overlay.childElementCount) this.closeOverlay();
      this.menu.hidden = true;
      return;
    }
    if (event.key === "Tab" && this.overlay.childElementCount) this.trapFocus(event);
    if (
      event.target === this.box &&
      event.key === "Enter" &&
      !event.shiftKey &&
      !event.isComposing
    ) {
      event.preventDefault();
      this.sendBox();
    }
  }

  // Inside a shadow root (the operator preview) document.activeElement is the host, not the focused control.
  private activeElement = () => (this.root.getRootNode() as Document | ShadowRoot).activeElement;

  private trapFocus(event: KeyboardEvent): void {
    const items = [...this.overlay.querySelectorAll<HTMLElement>("button")];
    const first = items[0];
    const last = items[items.length - 1];
    if (!first || !last) return;
    if (event.shiftKey && this.activeElement() === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && this.activeElement() === last) {
      event.preventDefault();
      first.focus();
    }
  }

  private sendBox(): void {
    const text = this.box.value.trim();
    if (!text || text.length > MESSAGE_MAX_CHARS || this.busy()) return;
    this.pendingText = text;
    this.box.value = "";
    this.updateComposer();
    void this.deps.client.send(text);
  }
  private busy = () => this.state.status === "submitted" || this.state.status === "streaming";

  // ---- overlays
  private showOverlay(content: HTMLElement, focus: string): void {
    this.overlay.replaceChildren(h("div", { class: "scrim" }), content);
    this.overlay.querySelector<HTMLElement>(focus)?.focus();
  }
  private closeOverlay(): void {
    this.overlay.replaceChildren();
    this.opener?.focus();
    this.opener = undefined;
  }

  private openSource(pill: HTMLElement): void {
    const source = this.sourceFor(Number(pill.dataset.n));
    if (!source) return;
    this.opener = pill;
    const where = [source.title, ...source.section].join(" › ");
    const page = source.pageStart ? ` · ${this.t.page} ${source.pageStart}` : "";
    const canView =
      this.deps.config.citationVisibility === "viewer" &&
      source.fileId &&
      this.state.conversationId;
    const sheet = h(
      "div",
      { class: "sheet", role: "dialog", "aria-modal": "true", "aria-label": sectionName(source) },
      h("small", {}, where + page),
      h("h3", {}, sectionName(source)),
      h("blockquote", {}, source.snippet),
      h(
        "div",
        { class: "row" },
        button(this.t.closeSheet, "sheet-close", { class: "ghost" }),
        ...(canView ? [button(this.t.viewDocument, "viewer", { "data-n": String(source.n) })] : []),
      ),
    );
    this.showOverlay(sheet, "[data-action=sheet-close]");
  }

  private sourceFor(n: number): Source | undefined {
    for (const message of this.state.messages) {
      const source = sourcesOf(message.parts).get(n);
      if (source) return source;
    }
  }

  private async openViewer(trigger: HTMLElement): Promise<void> {
    const n = Number(trigger.dataset.n);
    const source = this.sourceFor(n);
    const conversationId = this.state.conversationId;
    const sheet = this.overlay.querySelector<HTMLElement>(".sheet");
    if (!source || !conversationId || !sheet) return;
    const view = h("div", { class: "doc" }, this.t.loadingDocument);
    sheet.replaceChildren(
      h("h3", {}, source.title),
      view,
      h("div", { class: "row" }, button(this.t.closeSheet, "sheet-close", { class: "ghost" })),
    );
    try {
      const { blocks } = await this.deps.services.loadPreview(conversationId, n);
      const cited = new Set(source.blockIds ?? []);
      const firstHit = Math.max(
        0,
        blocks.findIndex((block) => cited.has(block.blockId)),
      );
      const from = Math.max(0, firstHit - PREVIEW_CONTEXT_BLOCKS);
      view.replaceChildren(
        ...blocks
          .slice(from, firstHit + PREVIEW_CONTEXT_BLOCKS)
          .map((block) =>
            cited.has(block.blockId)
              ? h("p", {}, h("mark", { "data-block": block.blockId }, block.text))
              : h("p", { "data-block": block.blockId }, block.text),
          ),
      );
      view.querySelector("mark")?.scrollIntoView?.({ block: "center" });
    } catch (error) {
      view.textContent = this.explain(error);
    }
  }

  private openErase(): void {
    const dialog = h(
      "div",
      {
        class: "sheet",
        role: "alertdialog",
        "aria-modal": "true",
        "aria-label": this.t.eraseTitle,
      },
      h("h3", {}, this.t.eraseTitle),
      h("small", {}, this.t.eraseBody),
      h(
        "div",
        { class: "row" },
        button(this.t.keep, "erase-cancel", { class: "ghost" }),
        button(this.t.eraseConfirm, "erase-confirm", { class: "danger" }),
      ),
    );
    this.showOverlay(dialog, "[data-action=erase-cancel]");
  }

  private async confirmErase(): Promise<void> {
    try {
      await this.deps.services.eraseVisitor();
      this.deps.client.reset();
      this.overlay.replaceChildren();
    } catch (error) {
      this.closeOverlay();
      this.showBanner(this.explain(error));
    }
  }

  // ---- identity
  private identityVisible(): boolean {
    const mode = this.deps.config.identityForm;
    if (mode === "off" || this.identified) return false;
    if (mode === "optional" && this.skipped) return false;
    return this.identityOpen || this.state.requiresIdentity;
  }

  private skipIdentity(): void {
    this.skipped = true;
    this.identityOpen = false;
    try {
      sessionStorage.setItem(SKIP_KEY, "1");
    } catch {
      /* in-memory only */
    }
    this.render();
  }

  private identityForm(): HTMLFormElement {
    const field = (name: "name" | "email", label: string, type: string) =>
      h(
        "div",
        { class: "field" },
        h("label", { for: `tw-${name}` }, label),
        h("input", {
          id: `tw-${name}`,
          name,
          type,
          autocomplete: name,
          maxlength: name === "name" ? NAME_MAX_CHARS : EMAIL_MAX_CHARS,
        }),
        h("div", { class: "err", "data-slot": name }),
      );
    const optional = this.deps.config.identityForm === "optional";
    const form = h(
      "form",
      { "data-identity": "", novalidate: "" },
      h("p", { class: "greet" }, this.t.identityIntro),
      field("name", this.t.name, "text"),
      field("email", this.t.email, "email"),
      h(
        "div",
        { class: "row" },
        ...(optional ? [button(this.t.skip, "skip-identity", { class: "ghost" })] : []),
        h("button", { type: "submit" }, this.t.continue),
      ),
    );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      void this.submitIdentity(form);
    });
    return form;
  }

  private async submitIdentity(form: HTMLFormElement): Promise<void> {
    const input = (name: string) => form.elements.namedItem(name) as HTMLInputElement;
    const name = input("name").value.trim();
    const email = input("email").value.trim();
    const problems: Record<string, string> = {};
    if (!name) problems.name = this.t.nameRequired;
    if (!EMAIL.test(email)) problems.email = this.t.emailInvalid;
    for (const field of ["name", "email"]) {
      const slot = form.querySelector(`[data-slot=${field}]`)!;
      const message = problems[field];
      slot.textContent = message ?? "";
      if (message) slot.setAttribute("data-field-error", "");
      else slot.removeAttribute("data-field-error");
      input(field).setAttribute("aria-invalid", String(Boolean(message)));
    }
    if (Object.keys(problems).length) {
      form.querySelector<HTMLElement>("[aria-invalid=true]")?.focus();
      return;
    }
    try {
      await this.deps.services.saveIdentity({ name, email });
      const fromError = this.state.requiresIdentity;
      this.identityOpen = false;
      this.identified = true;
      if (fromError) this.box.value = this.pendingText;
      this.render();
    } catch (error) {
      this.showBanner(this.explain(error));
    }
  }

  // ---- rendering
  /** The catalog wording for whatever a service threw. */
  private explain(error: unknown): string {
    return errorMessage((error as { code?: string }).code ?? "", this.deps.locale);
  }

  private showBanner(message: string): void {
    this.banner.textContent = message;
    this.banner.hidden = !message;
  }

  private updateComposer(): void {
    const length = this.box.value.length;
    const streaming = this.busy();
    this.counter.textContent =
      length >= MESSAGE_MAX_CHARS * COUNTER_SHOW_RATIO ? `${length}/${MESSAGE_MAX_CHARS}` : "";
    this.counter.classList.toggle("over", length > MESSAGE_MAX_CHARS);
    this.submit.textContent = streaming ? "■" : "→";
    this.submit.setAttribute("aria-label", streaming ? this.t.stop : this.t.send);
    this.submit.dataset.action = streaming ? "stop" : "send";
  }

  private message(message: ChatMessage): { el: HTMLElement; sig: string } {
    const text = textOf(message);
    const sources = sourcesOf(message.parts);
    const sig = `${message.role}|${text}|${[...sources.keys()].join()}|${message.interrupted ?? ""}`;
    const cached = this.rows.get(message.id);
    if (cached?.sig === sig) return cached;
    const el = cached?.el ?? h("div", { class: "msg", "data-role": message.role });
    if (message.role === "user") el.textContent = text;
    else {
      renderAnswer(el, text, sources, this.t);
      if (message.interrupted) el.append(h("small", {}, this.t.interrupted));
    }
    const row = { el, sig };
    this.rows.set(message.id, row);
    return row;
  }

  private render(): void {
    const { state } = this;
    const atBottom =
      this.list.scrollHeight - this.list.scrollTop - this.list.clientHeight < SCROLL_STICK_PX;
    const identity = this.identityVisible();
    const form = this.body.querySelector("form");
    if (identity && !form) this.body.replaceChildren(this.identityForm());
    else if (!identity && form) this.body.replaceChildren(this.list);
    const wanted = new Set(state.messages.map((message) => message.id));
    for (const [id, row] of this.rows) {
      if (!wanted.has(id)) {
        row.el.remove();
        this.rows.delete(id);
      }
    }
    if (!this.list.querySelector(".greet"))
      this.list.prepend(h("p", { class: "greet" }, this.deps.config.greeting));
    state.messages.forEach((message, index) => {
      const { el } = this.message(message);
      const slot = this.list.children[index + 1] ?? null;
      if (slot !== el) this.list.insertBefore(el, slot);
    });
    this.showBanner(state.status === "error" && state.error ? state.error.message : "");
    this.status.textContent = this.busy() ? (state.statusLabel ?? "…") : "";
    this.updateComposer();
    this.box.disabled = identity;
    if (this.previousStatus === "streaming" && state.status === "ready")
      this.deps.services.unread();
    this.previousStatus = state.status;
    if (atBottom) this.list.scrollTop = this.list.scrollHeight;
  }
}

export function mountApp(root: HTMLElement, deps: AppDeps): App {
  return new FrameApp(root, deps);
}
