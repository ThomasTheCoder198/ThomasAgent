import { describe, expect, it } from "vitest";

import { validateOrigin } from "./origin";

describe("validateOrigin (mirrors core's NormalizeOrigin, R3)", () => {
  it.each([
    ["https://Example.com", "https://example.com"],
    ["  https://shop.example.com:8443  ", "https://shop.example.com:8443"],
    ["https://example.com:443", "https://example.com"],
    ["https://example.com/", "https://example.com"],
    ["http://localhost:3000", "http://localhost:3000"],
    ["http://127.0.0.1:8300", "http://127.0.0.1:8300"],
    ["https://bücher.example", "https://xn--bcher-kva.example"],
  ])("accepts %s as %s", (raw, origin) => {
    expect(validateOrigin(raw)).toEqual({ ok: true, origin });
  });

  it.each([
    ["", "required"],
    ["   ", "required"],
    ["example.com", "invalid"],
    ["https://*.example.com", "invalid"],
    ["https://example.com/docs", "invalid"],
    ["https://example.com?x=1", "invalid"],
    ["https://example.com#top", "invalid"],
    ["https://user:pw@example.com", "invalid"],
    ["ftp://example.com", "invalid"],
    ["https://example.com:99999", "invalid"],
    ["https://example.com:0", "invalid"],
    ["https://example.com:", "invalid"],
    ["https:example.com", "invalid"],
    ["https://example.com/path/..", "invalid"],
    ["https://example.com\\", "invalid"],
    ["https://exam\nple.com", "invalid"],
    ["http://example.com", "insecure"],
  ])("refuses %j as %s", (raw, problem) => {
    expect(validateOrigin(raw)).toEqual({ ok: false, problem });
  });
});
