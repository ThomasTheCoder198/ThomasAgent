import { WIDGET_DEV_HTTP_HOSTS } from "./contract";

export type OriginProblem = "required" | "invalid" | "insecure";
export type OriginResult = { ok: true; origin: string } | { ok: false; problem: OriginProblem };

/** What core's NormalizeOrigin refuses outright: a wildcard, a query or a fragment. */
const FORBIDDEN = /[*?#]/;
/** Check the raw shape before WHATWG URL can repair paths, slashes or embedded whitespace. */
const BARE_ORIGIN = /^https?:\/\/[^\s/\\]+\/?$/i;

/** A bare http(s) origin: no path beyond one slash, no userinfo (core's isBare). */
function isBareWebOrigin(url: URL): boolean {
  const web = url.protocol === "https:" || url.protocol === "http:";
  return (
    web &&
    url.pathname === "/" &&
    url.username === "" &&
    url.password === "" &&
    url.hostname !== "" &&
    url.port !== "0"
  );
}

function parseUrl(text: string): URL | null {
  try {
    return new URL(text);
  } catch {
    return null;
  }
}

/**
 * An allowed site as core stores it (R3): `scheme://host[:port]`, https (http only for a dev host), lower-cased,
 * default port dropped, IDN as punycode. The URL parser does the host and port work; the rest mirrors core's refusals.
 * A single trailing slash is forgiven (pasted from an address bar); a longer path is not.
 */
export function validateOrigin(raw: string): OriginResult {
  const text = raw.trim();
  if (text === "") return { ok: false, problem: "required" };
  const url = FORBIDDEN.test(text) || !BARE_ORIGIN.test(text) || /:\/?$/.test(text) ? null : parseUrl(text);
  if (!url || !isBareWebOrigin(url)) return { ok: false, problem: "invalid" };
  if (url.protocol === "http:" && !WIDGET_DEV_HTTP_HOSTS.includes(url.hostname)) {
    return { ok: false, problem: "insecure" };
  }
  return { ok: true, origin: url.origin };
}
