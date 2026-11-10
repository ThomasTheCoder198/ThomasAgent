import type { ChatApi } from "../../../../widget/src/frame/client/chat-client";
import { CHAT_PATHS } from "@/features/chat/contract";
import type { Locale } from "@/i18n/config";
import { apiFetchPage, mutationHeaders } from "@/lib/api/client";

const CONVERSATION_HEADER = "X-Conversation-Id";
const CHAT_PATH = "/chat";
const RUN_STOP = /^\/runs\/([^/]+)\/stop$/;
const MESSAGES = /^\/conversations\/([^/]+)\/messages$/;
const SUBMIT = "submit-message";

export type PreviewApi = ChatApi & {
  /** Forget the conversation id so the next message opens a fresh chat. */
  newConversation(): void;
};

type Scope = { orgId: string; agentId: string; locale: () => Locale };
/** The widget bundle's `responseError`: catalog code to the visitor-facing wording. */
type ErrorOf = (response: Response, locale: Locale) => Promise<Error>;

/**
 * The widget frame's chat transport, pointed at the operator's own chat route instead of the public visitor API: the
 * session cookie authenticates, so no visitor, public key or allowed origin exists and no widget cap is touched.
 */
export function createPreviewApi(
  { orgId, agentId, locale: currentLocale }: Scope,
  responseError: ErrorOf,
): PreviewApi {
  let conversationId = crypto.randomUUID();
  return {
    // Read per use: the operator can change the widget language while a conversation is open.
    get locale() {
      return currentLocale();
    },
    newConversation() {
      conversationId = crypto.randomUUID();
    },
    async request(path, options = {}) {
      const locale = currentLocale();
      const stop = RUN_STOP.exec(path);
      const isChat = path === CHAT_PATH;
      let body = options.body;
      if (isChat) {
        const sent = JSON.parse(String(options.body ?? "{}")) as { message?: unknown };
        body = JSON.stringify({ id: conversationId, trigger: SUBMIT, message: sent.message, agentId });
      }
      const url = isChat
        ? CHAT_PATHS.chat(orgId)
        : stop
          ? CHAT_PATHS.stop(orgId, decodeURIComponent(stop[1] ?? ""))
          : "";
      const response = await fetch(url, {
        ...options,
        body,
        headers: mutationHeaders(locale),
        credentials: "same-origin",
      });
      if (!response.ok) throw await responseError(response, locale);
      if (!isChat) return response;
      // The chat client reads the conversation id from this header; without it it would search the visitor list.
      const headers = new Headers(response.headers);
      headers.set(CONVERSATION_HEADER, conversationId);
      return new Response(response.body, { status: response.status, headers });
    },
    // Reloading a cut stream reads this chat's own messages; any other list (the visitor's history) is empty here.
    async page<T>(path: string) {
      const locale = currentLocale();
      const messages = MESSAGES.exec(path);
      if (!messages) return { data: [] as T, cursor: null };
      const { data, page } = await apiFetchPage<T>(
        `${CHAT_PATHS.conversation(orgId, decodeURIComponent(messages[1] ?? ""))}/messages`,
        { locale },
      );
      return { data, cursor: page.cursor ?? null };
    },
  };
}
