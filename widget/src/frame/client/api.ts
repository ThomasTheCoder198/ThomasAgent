import type { Session } from "./session";
import { ErrorCode } from "./error-codes";

export type Locale = "vi" | "en";
export const HTTP_UNAUTHORIZED = 401;
const HTTP_NO_CONTENT = 204;
const HEADER_RETRY_AFTER = "Retry-After";
const DEFAULT_RETRY_SECONDS = 1;

export function errorMessage(
  code: string,
  locale: Locale = "vi",
  retryAfterSeconds = DEFAULT_RETRY_SECONDS,
): string {
  const english = locale === "en";
  switch (code) {
    case ErrorCode.RATE_LIMITED:
      return english
        ? `Please try again in ${retryAfterSeconds} seconds.`
        : `Bạn gửi hơi nhanh, thử lại sau ${retryAfterSeconds} giây`;
    case ErrorCode.WIDGET_BUDGET_EXCEEDED:
      return english
        ? "We need to pause for now. Please come back later."
        : "Cuộc trò chuyện tạm dừng. Bạn vui lòng quay lại sau nhé.";
    case ErrorCode.VISITOR_IDENTITY_REQUIRED:
      return english
        ? "Please enter your name and email to continue."
        : "Bạn vui lòng nhập tên và email để tiếp tục.";
    case ErrorCode.WIDGET_NOT_FOUND:
    case ErrorCode.VISITOR_TOKEN_INVALID:
      return english ? "Widget unavailable." : "Widget không khả dụng.";
    case ErrorCode.VISITOR_RUN_IN_PROGRESS:
      return english
        ? "Please wait for the current reply."
        : "Bạn vui lòng chờ câu trả lời hiện tại.";
    case ErrorCode.CONVERSATION_NOT_FOUND:
      return english ? "Conversation unavailable." : "Cuộc trò chuyện không khả dụng.";
    default:
      return english
        ? "Something went wrong. Please try again later."
        : "Đã có lỗi xảy ra. Bạn vui lòng thử lại sau.";
  }
}

export class WidgetError extends Error {
  readonly requiresIdentity: boolean;
  constructor(
    readonly code: string,
    readonly locale: Locale = "vi",
    readonly retryAfterSeconds = DEFAULT_RETRY_SECONDS,
  ) {
    super(errorMessage(code, locale, retryAfterSeconds));
    this.name = "WidgetError";
    this.requiresIdentity = code === ErrorCode.VISITOR_IDENTITY_REQUIRED;
  }
}

export async function responseError(
  response: Response,
  locale: Locale = "vi",
): Promise<WidgetError> {
  const body = (await response.json().catch(() => ({}))) as {
    error?: { code?: string; details?: { retryAfterSeconds?: number } };
    retryAfterSeconds?: number;
  };
  const retry =
    body.error?.details?.retryAfterSeconds ??
    body.retryAfterSeconds ??
    Number(response.headers.get(HEADER_RETRY_AFTER));
  return new WidgetError(
    body.error?.code ?? ErrorCode.INTERNAL_ERROR,
    locale,
    Number.isFinite(retry) && retry > 0 ? Math.ceil(retry) : DEFAULT_RETRY_SECONDS,
  );
}

export function widgetPath(key: string): string {
  return `/public/v1/widgets/${encodeURIComponent(key)}`;
}

export function requestHeaders(locale: Locale = "vi", init?: HeadersInit): Headers {
  const headers = new Headers(init);
  headers.set("X-Request-Id", `req_${crypto.randomUUID()}`);
  headers.set("Accept-Language", locale);
  return headers;
}

export class WidgetApi {
  constructor(
    readonly key: string,
    readonly session: Session,
    // Wrapped, not passed bare: a method call on the instance would invoke fetch with the wrong `this` in browsers.
    private readonly fetcher: typeof fetch = (input, init) => fetch(input, init),
    readonly locale: Locale = "vi",
  ) {}

  async request(path: string, options: RequestInit = {}): Promise<Response> {
    const execute = async (refresh: boolean) => {
      const session = await this.session.get(refresh);
      const headers = requestHeaders(this.locale, options.headers);
      headers.set("Authorization", `Bearer ${session.token}`);
      if (options.body) headers.set("Content-Type", "application/json");
      options.signal?.throwIfAborted();
      return this.fetcher(`${widgetPath(this.key)}${path}`, {
        ...options,
        headers,
        credentials: "omit",
      });
    };
    let response = await execute(false);
    if (response.status === HTTP_UNAUTHORIZED) {
      await response.body?.cancel();
      response = await execute(true);
    }
    if (!response.ok) throw await responseError(response, this.locale);
    return response;
  }

  async page<T>(path: string): Promise<{ data: T; cursor: string | null }> {
    const response = await this.request(path);
    const body = (await response.json()) as {
      data: T;
      meta?: { page?: { cursor?: string | null } };
    };
    return { data: body.data, cursor: body.meta?.page?.cursor ?? null };
  }

  async data<T>(path: string, options?: RequestInit): Promise<T> {
    const response = await this.request(path, options);
    if (response.status === HTTP_NO_CONTENT) return undefined as T;
    return ((await response.json()) as { data: T }).data;
  }
}
