import type { Locale } from "@/i18n/config";
import { ApiError, networkError } from "@/lib/api/client";
import { errorDefinitions, type ErrorCode } from "@/lib/errors/codes.gen";

const isCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);

type Envelope = { error?: { code?: string; message?: string; requestId?: string } };

/**
 * Errors reach `useChat` either as an HTTP failure before the stream (core's JSON envelope, R5) or as the
 * stream's `error` part, whose text is the catalog code (Q9). Both become one ApiError, so the toast shows the
 * catalog message in the user's language and never a raw network string (frontend rule 9). The SDK drops an error
 * part's `requestId`, so the caller passes the id of the request that started the run (core echoes it).
 */
export function toStreamError(err: unknown, locale: Locale, requestId?: string): ApiError {
  if (err instanceof ApiError) return err;
  const text = err instanceof Error ? err.message.trim() : "";
  try {
    const envelope = JSON.parse(text) as Envelope;
    const code = envelope.error?.code;
    if (code && isCode(code)) {
      return new ApiError(
        code,
        errorDefinitions[code].message[locale],
        errorDefinitions[code].httpStatus,
        undefined,
        envelope.error?.requestId ?? requestId,
      );
    }
  } catch {
    // not JSON: fall through to the plain-code check
  }
  if (isCode(text)) {
    const spec = errorDefinitions[text];
    return new ApiError(text, spec.message[locale], spec.httpStatus, undefined, requestId);
  }
  return networkError(locale);
}

/** A tool error's text is the catalog code (Q9): show its message in the user's language, else the plain fallback. */
export function toolErrorText(text: string | undefined, locale: Locale, fallback: string): string {
  return text && isCode(text) ? errorDefinitions[text].message[locale] : fallback;
}
