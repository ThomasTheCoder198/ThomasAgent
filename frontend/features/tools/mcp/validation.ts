import type { FieldError } from "@/lib/api/field-errors";
import { runeLength } from "@/lib/validation";

import type { MCPServerCreate } from "./types";
export const MCP_NAME_MAX = 80;
export const MCP_SLUG_MAX = 20;
const MCP_SECRET_MAX_BYTES = 4096;
const MCP_SLUG_PATTERN = /^[a-z][a-z0-9]{1,19}$/;
const BLOCKED_HEADERS = new Set([
  "host",
  "cookie",
  "content-length",
  "transfer-encoding",
  "connection",
  "mcp-session-id",
]);
export const suggestSlug = (name: string) =>
  name
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/đ/g, "d")
    .replace(/[^a-z0-9]+/g, "")
    .replace(/^[0-9]+/, "")
    .slice(0, MCP_SLUG_MAX);
/** A header value: not blank, within core's byte limit, and no control characters other than tab. */
export const isValidSecret = (value: string) =>
  !!value.trim() &&
  new TextEncoder().encode(value).length <= MCP_SECRET_MAX_BYTES &&
  ![...value].some((character) => character !== "\t" && (character < " " || character === "\u007f"));
export function validateMcp(input: MCPServerCreate) {
  const fields: FieldError[] = [];
  if (!input.name.trim() || runeLength(input.name.trim()) > MCP_NAME_MAX)
    fields.push({ field: "name", code: "INVALID" });
  if (!MCP_SLUG_PATTERN.test(input.slug)) fields.push({ field: "slug", code: "INVALID" });
  if (!validUrl(input.url)) fields.push({ field: "url", code: "INVALID" });
  if (input.authKind === "header" && !validHeader(input.headerName ?? ""))
    fields.push({ field: "headerName", code: "INVALID" });
  return fields;
}
function validUrl(value: string) {
  try {
    const url = new URL(value);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password || url.hash) return false;
    return true;
  } catch {
    return false;
  }
}
function validHeader(value: string) {
  return /^[A-Za-z0-9-]{1,64}$/.test(value) && !BLOCKED_HEADERS.has(value.toLowerCase());
}
