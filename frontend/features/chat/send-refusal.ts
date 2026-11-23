import type { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

/**
 * Codes core answers before it stores anything for a send (`Begin` refuses the message): the thread rolls back to
 * what core holds, and the text and attachment chips go back to the composer. The budget refusal (D1) has its own
 * notice; the attachment ones are told by the catalog toast and the chips themselves.
 */
const ATTACHMENT_REFUSALS: ReadonlySet<string> = new Set([
  ErrorCode.ATTACHMENT_NOT_READY,
  ErrorCode.ATTACHMENT_VISION_UNAVAILABLE,
  ErrorCode.ATTACHMENT_LIMIT_REACHED,
  ErrorCode.ATTACHMENT_NOT_FOUND,
]);

export const isAttachmentRefusal = (error: ApiError | undefined) =>
  error !== undefined && ATTACHMENT_REFUSALS.has(error.code);
