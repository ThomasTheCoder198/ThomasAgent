import type { Locale } from "@/i18n/config";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";

const isCatalogCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);

/**
 * Core's Google callback redirects to `/login?error=<CODE>`. Only a code in the shared catalog is mapped; anything
 * else (a stale link, someone typing into the URL) gets the generic message, so query text is never rendered.
 */
export function loginErrorMessage(code: string | undefined, locale: Locale): string | undefined {
  if (!code) return undefined;
  const known = isCatalogCode(code) ? code : ErrorCode.INTERNAL_ERROR;
  return errorDefinitions[known].message[locale];
}
