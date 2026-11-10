"use client";

import { useLocale, useTranslations } from "next-intl";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type CSSProperties,
  type KeyboardEvent,
  type RefObject,
} from "react";
import { createPortal } from "react-dom";

import type { ChatClient } from "../../../../widget/src/frame/client/chat-client";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";

import type { WidgetFields } from "../draft";
import { loadPreviewBundle, type PreviewBundle } from "./previewBundle";
import { createPreviewApi, type PreviewApi } from "./previewApi";
import { previewConfigOf, restrictCitations } from "./preview";
import { usePreviewFrame } from "./usePreviewFrame";

const SAVE_BAR = "[data-save-bar-visible]";
/** Matches the real widget: the bubble sits 16px from the corner and the panel opens 72px above its edge. */
const CORNER_PX = 16;
const PANEL_GAP_PX = 72;
const COMPACT_QUERY = "(max-width: 480px)";
const OVERLAY = ".overlay";
const MENU = ".menu:not([hidden])";

type Props = {
  orgId: string;
  agentId: string;
  agentName: string;
  /** The unsaved form state: the preview follows it, not the stored widget. */
  fields: WidgetFields;
};

/** The newest draft fields, for callbacks that outlive a render. */
class LiveSettings {
  constructor(public fields: WidgetFields) {}
  update(fields: WidgetFields) {
    this.fields = fields;
  }
}

const noSubscription = () => () => {};

function useMedia(query: string): boolean {
  const [matches, setMatches] = useState(false);
  useEffect(() => {
    const list = window.matchMedia(query);
    const read = () => setMatches(list.matches);
    read();
    list.addEventListener("change", read);
    return () => list.removeEventListener("change", read);
  }, [query]);
  return matches;
}

/** The Save bar slides up over the page's bottom edge while there are unsaved edits; the bubble rides above it. */
function useSaveBarClearance(): number {
  const [clearance, setClearance] = useState(0);
  useEffect(() => {
    let watched: Element | null = null;
    const resize = new ResizeObserver(() => measure());
    function measure() {
      const bar = document.querySelector<HTMLElement>(SAVE_BAR);
      setClearance(bar ? bar.offsetHeight : 0);
      if (bar !== watched) {
        if (watched) resize.unobserve(watched);
        if (bar) resize.observe(bar);
        watched = bar;
      }
    }
    measure();
    // The bar toggles a data attribute rather than mounting, so watch attribute changes under the page.
    const mutations = new MutationObserver(measure);
    mutations.observe(document.body, {
      attributes: true,
      attributeFilter: ["data-save-bar-visible"],
      subtree: true,
      childList: true,
    });
    return () => {
      mutations.disconnect();
      resize.disconnect();
    };
  }, []);
  return clearance;
}

type Chat = { api: PreviewApi; client: ChatClient; shown: ChatClient };

/** The generated widget bundle, loaded once on mount; `missing` means nobody built it. */
function usePreviewBundle(): { loaded?: PreviewBundle; missing: boolean } {
  const [state, setState] = useState<{ loaded?: PreviewBundle; missing: boolean }>({ missing: false });
  useEffect(() => {
    let live = true;
    loadPreviewBundle().then(
      (loaded) => live && setState({ loaded, missing: false }),
      () => live && setState({ missing: true }),
    );
    return () => {
      live = false;
    };
  }, []);
  return state;
}

/** The chat outlives panel open/close and draft edits; only the Agent changing makes a new one. */
function usePreviewChat(
  bundle: PreviewBundle | undefined,
  orgId: string,
  agentId: string,
  live: LiveSettings,
) {
  return useMemo((): Chat | undefined => {
    if (!bundle) return undefined;
    const api = createPreviewApi({ orgId, agentId, locale: () => live.fields.locale }, bundle.responseError);
    const base = bundle.createChatClient(api);
    // Not a spread: the client's methods live on its prototype.
    const client: ChatClient = {
      get state() {
        return base.state;
      },
      send: (text) => base.send(text),
      stop: () => base.stop(),
      load: (id) => base.load(id),
      onChange: (listener) => base.onChange(listener),
      // A new chat needs a new conversation id on the operator route too.
      reset: () => {
        api.newConversation();
        base.reset();
      },
    };
    return { api, client, shown: restrictCitations(client, () => live.fields.citation) };
  }, [bundle, orgId, agentId, live]);
}

function previewLayout(bundle: PreviewBundle | undefined, compact: boolean, bottom: number) {
  const frame: CSSProperties = { ...bundle?.FRAME_STYLE };
  const lift = bottom + PANEL_GAP_PX;
  const panel: CSSProperties = compact
    ? { ...frame, inset: 0, width: "auto", height: "auto", borderRadius: 0, zIndex: 50 }
    : { ...frame, bottom: lift, height: `min(640px, calc(100dvh - ${lift + CORNER_PX}px))`, zIndex: 40 };
  const bubble: CSSProperties = { ...bundle?.BUBBLE_STYLE, bottom, zIndex: 40 };
  return { panel, bubble };
}

type PanelProps = {
  style: CSSProperties;
  host: RefObject<HTMLDivElement | null>;
  missing: boolean;
  lang: string;
  onKeyDownCapture: (event: KeyboardEvent) => void;
};

function PreviewPanel({ style, host, missing, lang, onKeyDownCapture }: PanelProps) {
  const t = useTranslations("widgetPreview");
  return (
    <div
      role="dialog"
      aria-label={t("panelLabel")}
      onKeyDownCapture={onKeyDownCapture}
      style={{ ...style, display: "flex", flexDirection: "column", overflow: "hidden" }}
      lang={lang}
    >
      <p className="bg-muted text-muted-foreground m-0 px-3 py-1.5 text-xs">
        <b className="text-foreground font-semibold">{t("label")}</b> · {t("notVisitor")}
      </p>
      {missing ? (
        <p role="alert" className="text-destructive m-0 p-4 text-sm">
          {t("bundleMissing")}
        </p>
      ) : (
        <div ref={host} className="min-h-0 flex-1" />
      )}
    </div>
  );
}

type BubbleProps = {
  ref: RefObject<HTMLButtonElement | null>;
  open: boolean;
  style: CSSProperties;
  widgetStyled: boolean;
  label: string;
  onToggle: () => void;
};

function PreviewBubble({ ref, open, style, widgetStyled, label, onToggle }: BubbleProps) {
  const t = useTranslations("widgetPreview");
  return (
    <button
      ref={ref}
      type="button"
      aria-expanded={open}
      aria-label={open ? t("bubbleClose") : t("bubbleOpen")}
      onClick={onToggle}
      style={style}
      className={cn(
        "focus-visible:outline-ring focus-visible:outline-2 focus-visible:outline-offset-2",
        // Before the bundle arrives (or when it is missing) there is no widget style to copy.
        !widgetStyled &&
          "bg-primary text-primary-foreground fixed right-4 min-h-14 min-w-14 rounded-full px-4 font-semibold",
      )}
    >
      {label}
    </button>
  );
}

/**
 * The operator's bot preview: the widget's own bubble and chat UI, drawn from the unsaved draft and answered by this
 * Agent through the operator's session. It is not the visitor path, so no visitor, cap or allowed origin is involved.
 */
export function WidgetPreview({ orgId, agentId, agentName, fields }: Props) {
  const uiLocale = useLocale() as Locale;
  const [open, setOpen] = useState(false);
  const mounted = useSyncExternalStore(
    noSubscription,
    () => true,
    () => false,
  );
  const compact = useMedia(COMPACT_QUERY);
  const clearance = useSaveBarClearance();
  const bubble = useRef<HTMLButtonElement>(null);
  const host = useRef<HTMLDivElement>(null);
  // The transport and the citation filter read these per use, so an edit applies to a chat that is already open.
  const [live] = useState(() => new LiveSettings(fields));
  useEffect(() => live.update(fields), [live, fields]);

  const bundle = usePreviewBundle();
  const chat = usePreviewChat(bundle.loaded, orgId, agentId, live);
  useEffect(() => () => void chat?.client.stop(), [chat]);

  const config = previewConfigOf(fields, agentName);
  const close = useCallback(() => setOpen(false), []);
  // Focus goes back to the bubble once it is visible again (full-screen panels hide it while open).
  const wasOpen = useRef(false);
  useEffect(() => {
    if (wasOpen.current && !open) bubble.current?.focus();
    wasOpen.current = open;
  }, [open]);
  usePreviewFrame(host, open, bundle.loaded, config, chat, orgId, close);

  useEffect(() => {
    if (!open) return;
    const textarea = host.current?.shadowRoot?.querySelector("textarea");
    textarea?.focus();
  }, [open, bundle.loaded, fields.locale]);

  // Escape first dismisses what the frame has open (menu, citation sheet); only a bare frame closes the panel.
  function onKeyDownCapture(event: KeyboardEvent) {
    if (event.key !== "Escape") return;
    const shadow = host.current?.shadowRoot;
    if (shadow?.querySelector(MENU) || shadow?.querySelector(OVERLAY)?.childElementCount) return;
    event.stopPropagation();
    close();
  }

  const layout = previewLayout(bundle.loaded, compact, CORNER_PX + clearance + (clearance ? CORNER_PX : 0));

  if (!mounted) return null;
  return createPortal(
    <>
      {open && (
        <PreviewPanel
          style={layout.panel}
          host={host}
          missing={bundle.missing}
          lang={uiLocale}
          onKeyDownCapture={onKeyDownCapture}
        />
      )}
      <PreviewBubble
        ref={bubble}
        open={open}
        style={open && compact ? { ...layout.bubble, visibility: "hidden" } : layout.bubble}
        widgetStyled={Boolean(bundle.loaded)}
        label={bundle.loaded?.CHAT_LABEL ?? "Chat"}
        onToggle={() => (open ? close() : setOpen(true))}
      />
    </>,
    document.body,
  );
}
