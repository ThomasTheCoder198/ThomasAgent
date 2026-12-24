const FIELD_CODES = [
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
export function jwksUrl(path: string, publicUrl?: string) {
  return publicUrl ? new URL(path, publicUrl).toString() : path;
}
