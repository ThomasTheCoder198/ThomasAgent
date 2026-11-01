import { ApiError } from "@/lib/api/client";
export const FIELD_CODES = [
  "REQUIRED",
  "INVALID",
  "NOT_CLOSED",
  "REMOTE_REF",
  "SCOPE_KEY",
  "TOO_DEEP",
  "TOO_LARGE",
  "DUPLICATE",
  "URL_NOT_ALLOWED",
  "NOT_PUBLIC_IN_MANIFEST",
  "TOO_MANY_TOOLS",
] as const;
export function fieldMessage(code: string): (typeof FIELD_CODES)[number] | "UNKNOWN" {
  return FIELD_CODES.find((known) => known === code) ?? "UNKNOWN";
}
export function fieldErrors(error: unknown): { field: string; code: string }[] {
  if (!(error instanceof ApiError) || !Array.isArray(error.details?.fields)) return [];
  return error.details.fields.filter(
    (entry): entry is { field: string; code: string } =>
      typeof entry?.field === "string" && typeof entry?.code === "string",
  );
}
export function jwksUrl(path: string, publicUrl?: string) {
  return publicUrl ? new URL(path, publicUrl).toString() : path;
}
