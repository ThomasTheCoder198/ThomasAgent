import type { WidgetConversation } from "../../types";
import { WidgetApi, WidgetError } from "./api";
import type { Locale } from "./api";
import { readSSE } from "./sse";
import type { StreamChunk } from "./sse";
import { ErrorCode } from "./error-codes";

export const CHAT_RELOAD_DELAY_MS = 1000;
const CONVERSATION_HEADER = "X-Conversation-Id";
const MESSAGE_CHUNKS = new Set([
  "start",
  "text-start",
  "text-delta",
  "text-end",
  "source-document",
  "data-status",
]);
// The encoder's tool chunks carry no state field: the state is the chunk type (the stored part uses the same names).
const TOOL_CHUNK_STATES = new Map([
  ["tool-input-start", "input-streaming"],
  ["tool-input-available", "input-available"],
  ["tool-output-available", "output-available"],
  ["tool-output-error", "output-error"],
  ["tool-output-denied", "output-denied"],
]);
type Part = Record<string, unknown>;
export interface ChatMessage {
  id: string;
  role: "user" | "assistant";
  parts: Part[];
  metadata?: { runId?: string };
  interrupted?: boolean;
}
export interface ChatState {
  conversationId?: string;
  messages: ChatMessage[];
  status: "ready" | "submitted" | "streaming" | "error";
  statusLabel?: string;
  error?: WidgetError;
  requiresIdentity: boolean;
}
export interface ChatClient {
  readonly state: ChatState;
  send(text: string): Promise<void>;
  stop(): Promise<void>;
  onChange(listener: (state: ChatState) => void): () => void;
  load(conversationId: string): Promise<void>;
  /** Starts a new conversation: drops the current thread and any in-flight reply. */
  reset(): void;
}

/** What the chat client needs from the API; the operator's Widget preview supplies its own (no visitor, no public key). */
export type ChatApi = Pick<WidgetApi, "request" | "page" | "locale">;

export function createChatClient(api: ChatApi): ChatClient {
  return new WidgetChatClient(api);
}

class WidgetChatClient implements ChatClient {
  private current: ChatState = { messages: [], status: "ready", requiresIdentity: false };
  private readonly listeners = new Set<(state: ChatState) => void>();
  private active?: AbortController;
  private reply?: ReplyStream;
  private reloadTimer?: ReturnType<typeof setTimeout>;
  private generation = 0;
  constructor(private readonly api: ChatApi) {}

  get state(): ChatState {
    return { ...this.current, messages: structuredClone(this.current.messages) };
  }
  onChange(listener: (state: ChatState) => void): () => void {
    this.listeners.add(listener);
    listener(this.state);
    return () => {
      this.listeners.delete(listener);
    };
  }
  private emit(): void {
    for (const listener of this.listeners) listener(this.state);
  }
  private cancelReload(): void {
    clearTimeout(this.reloadTimer);
    this.reloadTimer = undefined;
  }
  private fail(error: unknown): void {
    this.current.error =
      error instanceof WidgetError
        ? error
        : new WidgetError(ErrorCode.INTERNAL_ERROR, this.api.locale);
    this.current.requiresIdentity = this.current.error.requiresIdentity;
    this.current.status = "error";
  }

  private async discoverConversation(
    messageIds: string[],
    version: number,
  ): Promise<string | undefined> {
    let cursor: string | null = null;
    do {
      const page: { data: WidgetConversation[]; cursor: string | null } = await this.api.page<
        WidgetConversation[]
      >(`/conversations${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ""}`);
      for (const summary of page.data) {
        if (version !== this.generation) return;
        const messages =
          summary.messages ??
          (
            await this.api.page<ChatMessage[]>(
              `/conversations/${encodeURIComponent(summary.id)}/messages`,
            )
          ).data;
        if (messages.some((message) => messageIds.includes(message.id))) return summary.id;
      }
      cursor = page.cursor;
    } while (cursor);
  }

  reset(): void {
    this.cancelReload();
    this.active?.abort();
    this.active = undefined;
    this.generation++;
    this.current = { messages: [], status: "ready", requiresIdentity: false };
    this.emit();
  }

  async load(conversationId: string): Promise<void> {
    this.cancelReload();
    this.active?.abort();
    this.active = undefined;
    const version = ++this.generation;
    try {
      const page = await this.api.page<ChatMessage[]>(
        `/conversations/${encodeURIComponent(conversationId)}/messages`,
      );
      if (version !== this.generation) return;
      this.current = {
        messages: page.data.slice().reverse(),
        conversationId,
        status: "ready",
        requiresIdentity: false,
      };
    } catch (error) {
      if (version === this.generation) this.fail(error);
    }
    if (version === this.generation) this.emit();
  }

  async send(text: string): Promise<void> {
    if (this.active || !text.trim()) return;
    this.cancelReload();
    const version = ++this.generation;
    const controller = new AbortController();
    this.active = controller;
    const message: ChatMessage = {
      id: crypto.randomUUID(),
      role: "user",
      parts: [{ type: "text", text }],
      metadata: {},
    };
    this.current.messages.push(message);
    this.current.status = "submitted";
    this.current.error = undefined;
    this.current.statusLabel = undefined;
    const reply = new ReplyStream(this.current, this.api.locale, (error) => this.fail(error));
    this.reply = reply;
    this.emit();
    try {
      const response = await this.api.request("/chat", {
        method: "POST",
        signal: controller.signal,
        body: JSON.stringify({ conversationId: this.current.conversationId, message }),
      });
      if (version !== this.generation || controller.signal.aborted) {
        await response.body?.cancel();
        return;
      }
      this.current.conversationId =
        response.headers.get(CONVERSATION_HEADER) ?? this.current.conversationId;
      if (!response.body) throw new WidgetError(ErrorCode.INTERNAL_ERROR, this.api.locale);
      await readSSE(
        response.body,
        (chunk) => {
          if (version !== this.generation || controller.signal.aborted) return;
          reply.accept(chunk);
          this.emit();
        },
        controller.signal,
      );
    } catch (error) {
      if (!controller.signal.aborted && version === this.generation && !reply.assistant) {
        reply.terminalError = true;
        this.fail(error);
      }
    } finally {
      await this.settle(version, controller, reply, message.id);
    }
  }

  private async settle(
    version: number,
    controller: AbortController,
    reply: ReplyStream,
    messageId: string,
  ): Promise<void> {
    if (version !== this.generation) return;
    const messageIds = [messageId, ...(reply.assistant ? [reply.assistant.id] : [])];
    if (
      reply.finished &&
      !reply.terminalError &&
      !controller.signal.aborted &&
      !this.current.conversationId
    ) {
      try {
        const id = await this.discoverConversation(messageIds, version);
        if (version === this.generation) this.current.conversationId = id;
      } catch (error) {
        if (version === this.generation) this.fail(error);
      }
    }
    if (version !== this.generation) return;
    this.active = undefined;
    this.current.statusLabel = undefined;
    if (controller.signal.aborted) this.current.status = "ready";
    else if (!reply.finished && !reply.terminalError) {
      if (reply.assistant) reply.assistant.interrupted = true;
      this.current.status = "ready";
      this.reloadTimer = setTimeout(() => {
        void this.reloadInterrupted(messageIds, version);
      }, CHAT_RELOAD_DELAY_MS);
    }
    this.emit();
  }

  private async reloadInterrupted(messageIds: string[], version: number): Promise<void> {
    if (version !== this.generation) return;
    try {
      const id =
        this.current.conversationId ?? (await this.discoverConversation(messageIds, version));
      if (id && version === this.generation) await this.load(id);
    } catch (error) {
      if (version === this.generation) {
        this.fail(error);
        this.emit();
      }
    }
  }

  async stop(): Promise<void> {
    if (!this.active) return;
    const runId = this.reply?.assistant?.metadata?.runId;
    const version = this.generation;
    this.active.abort();
    this.cancelReload();
    if (!runId) return;
    try {
      await this.api.request(`/runs/${encodeURIComponent(runId)}/stop`, { method: "POST" });
    } catch (error) {
      if (version === this.generation) {
        this.fail(error);
        this.emit();
      }
    }
  }
}

class ReplyStream {
  assistant?: ChatMessage;
  finished = false;
  terminalError = false;
  private readonly textParts = new Map<unknown, Part>();
  constructor(
    private readonly state: ChatState,
    private readonly locale: Locale,
    private readonly fail: (error: WidgetError) => void,
  ) {}

  accept(chunk: StreamChunk): void {
    if (this.finished || this.terminalError) return;
    if (chunk.type === "error") {
      this.terminalError = true;
      const code =
        typeof chunk.code === "string"
          ? chunk.code
          : typeof chunk.errorText === "string"
            ? chunk.errorText
            : ErrorCode.INTERNAL_ERROR;
      this.fail(
        new WidgetError(
          code,
          this.locale,
          typeof chunk.retryAfterSeconds === "number" ? chunk.retryAfterSeconds : undefined,
        ),
      );
      return;
    }
    if (chunk.type === "finish") {
      this.finished = true;
      this.state.status = "ready";
      this.state.statusLabel = undefined;
      return;
    }
    if (!MESSAGE_CHUNKS.has(chunk.type) && !isToolChunk(chunk)) return;
    if (!this.assistant) {
      this.assistant = {
        id: typeof chunk.messageId === "string" ? chunk.messageId : crypto.randomUUID(),
        role: "assistant",
        parts: [],
      };
      this.state.messages.push(this.assistant);
    }
    this.state.status = "streaming";
    if (chunk.type === "start") {
      const meta = chunk.messageMetadata as { runId?: string; conversationId?: string } | undefined;
      this.assistant.metadata = { runId: meta?.runId };
      if (meta?.conversationId) this.state.conversationId = meta.conversationId;
    } else this.appendPart(this.assistant, chunk);
  }

  private appendPart(message: ChatMessage, chunk: StreamChunk): void {
    switch (chunk.type) {
      case "text-start":
      case "text-delta": {
        let part = this.textParts.get(chunk.id);
        if (!part) {
          part = { type: "text", text: "" };
          this.textParts.set(chunk.id, part);
          message.parts.push(part);
        }
        if (chunk.type === "text-delta" && typeof chunk.delta === "string")
          part.text = String(part.text) + chunk.delta;
        break;
      }
      case "source-document":
        message.parts.push({ ...chunk });
        break;
      case "data-status":
        this.state.statusLabel = (chunk.data as { label?: string } | undefined)?.label;
        break;
      default:
        if (isToolChunk(chunk)) {
          // Input and output payloads are never copied: the widget shows only name and state.
          const part = message.parts.find((p) => p.toolCallId === chunk.toolCallId);
          const state = TOOL_CHUNK_STATES.get(chunk.type);
          if (part) {
            part.state = state;
            if (typeof chunk.toolName === "string") part.toolName = chunk.toolName;
          } else
            message.parts.push({
              type: "dynamic-tool",
              toolCallId: chunk.toolCallId,
              toolName: typeof chunk.toolName === "string" ? chunk.toolName : "",
              state,
            });
        }
    }
  }
}

function isToolChunk(chunk: StreamChunk): boolean {
  return TOOL_CHUNK_STATES.has(chunk.type) && typeof chunk.toolCallId === "string";
}
