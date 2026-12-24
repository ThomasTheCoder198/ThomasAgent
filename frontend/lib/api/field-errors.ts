import { ApiError } from "./client";

/** One entry of a refusal's `details.fields`: the request field and its catalog field code. */
export type FieldError = { field: string; code: string };

/** The well-formed `details.fields` entries; empty for anything that is not an API refusal naming fields. */
export function fieldErrorsOf(error: unknown): FieldError[] {
  if (!(error instanceof ApiError) || !Array.isArray(error.details?.fields)) return [];
  return error.details.fields.filter(
    (entry): entry is FieldError => typeof entry?.field === "string" && typeof entry?.code === "string",
  );
}
