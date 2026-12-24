import { createElement, type ReactNode } from "react";
import { toast } from "sonner";

import type { Locale } from "@/i18n/config";
import { ApiError, networkError } from "@/lib/api/client";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";

/**
 * Every toast leaves on its own (Sonner pauses the timer while hovered or focused, and the close button stays):
 * confirmations quickly, errors after a longer read. No toast here carries a required action, so none is sticky.
 */
export const AUTO_DISMISS_MS = 4000;
export const ERROR_DISMISS_MS = 8000;
const HTTP_SERVER_ERROR = 500;

type ErrorContext = {
  locale: Locale;
  /** The localized "Request ID" label; the id itself is shown in mono next to it. */
  requestIdLabel: string;
};

export type ErrorNotice = { title: string; requestId?: string };

/**
 * Refusals of an approval decision that are not server errors but still need the id: the owner quotes it when the
 * sign they clicked had already been closed or never existed (the other tab, an expiry, a Stop).
 */
const REQUEST_ID_CODES: ReadonlySet<ErrorCode> = new Set([
  ErrorCode.TOOL_APPROVAL_CLOSED,
  ErrorCode.TOOL_APPROVAL_NOT_FOUND,
]);

/**
 * What to tell the user about a failure: the catalog message for the code in their language (never a raw
 * network string), and the request id for 5xx, where the operator needs it to find the log line, and for the
 * refused approval decisions above.
 */
export function describeError(error: unknown, locale: Locale): ErrorNotice {
  const failure = error instanceof ApiError ? error : networkError(locale);
  const title = errorDefinitions[failure.code]?.message[locale] ?? failure.message;
  const showsRequestId = failure.status >= HTTP_SERVER_ERROR || REQUEST_ID_CODES.has(failure.code);
  return { title, requestId: showsRequestId ? failure.requestId : undefined };
}

/** Passing the same `id` again updates that toast in place instead of stacking a new one (a batch of uploads). */
export function notifySuccess(title: string, description?: ReactNode, id?: string): string | number {
  return toast.success(title, { description, duration: AUTO_DISMISS_MS, id });
}

export function notifyInfo(title: string, description?: ReactNode): string | number {
  return toast.info(title, { description, duration: AUTO_DISMISS_MS });
}

/**
 * A failure with caller-supplied words (a storage upload has no core code to map). Title and detail sit in one
 * role="alert" node: Sonner's own live region is polite, and an error must interrupt, announced whole.
 */
export function notifyProblem(title: string, detail?: ReactNode): string | number {
  const notice = createElement(
    "span",
    { role: "alert", className: "flex flex-col gap-0.5" },
    title,
    detail
      ? createElement("span", { className: "text-muted-foreground text-[0.8125rem] font-normal" }, detail)
      : null,
  );
  return toast.error(notice, { duration: ERROR_DISMISS_MS, dismissible: true });
}

/** A toast's detail line quoting the request id in mono, or nothing when there is no id. */
export function requestIdDetail(label: string, requestId: string | undefined): ReactNode {
  if (!requestId) return undefined;
  return createElement(
    "span",
    null,
    `${label}: `,
    createElement("span", { className: "tabular" }, requestId),
  );
}

export function notifyError(error: unknown, { locale, requestIdLabel }: ErrorContext): string | number {
  const { title, requestId } = describeError(error, locale);
  return notifyProblem(title, requestIdDetail(requestIdLabel, requestId));
}
