import type { Locale } from "@/i18n/config";
import { ApiError, networkError } from "@/lib/api/client";
import { errorDefinitions, type ErrorCode } from "@/lib/errors/codes.gen";

const isCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);

type Envelope = {
  error?: { code?: string; message?: string; details?: Record<string, unknown>; requestId?: string };
};

/** Core's JSON error envelope (a failure before the stream), or undefined when the text is not one. */
function errorOfEnvelope(text: string, locale: Locale, requestId: string | undefined): ApiError | undefined {
  try {
    const { error } = JSON.parse(text) as Envelope;
    if (!error?.code || !isCode(error.code)) return undefined;
    const spec = errorDefinitions[error.code];
    return new ApiError(
      error.code,
      spec.message[locale],
      spec.httpStatus,
      error.details,
      error.requestId ?? requestId,
    );
  } catch {
    // not JSON: the caller falls through to the plain-code check
    return undefined;
  }
}

/**
 * Errors reach `useChat` either as an HTTP failure before the stream (core's JSON envelope, R5) or as the
 * stream's `error` part, whose text is the catalog code (Q9). Both become one ApiError, so the toast shows the
 * catalog message in the user's language and never a raw network string (frontend rule 9). The SDK drops an error
 * part's `requestId`, so the caller passes the id of the request that started the run (core echoes it). The envelope's
 * `details` ride along: a budget refusal (D1) needs its spent amount, cap and reset time.
 */
export function toStreamError(err: unknown, locale: Locale, requestId?: string): ApiError {
  if (err instanceof ApiError) return err;
  const text = err instanceof Error ? err.message.trim() : "";
  const fromEnvelope = errorOfEnvelope(text, locale, requestId);
  if (fromEnvelope) return fromEnvelope;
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
