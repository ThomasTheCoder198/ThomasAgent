import { describe, expect, it } from "vitest";
import { fieldMessage, jwksUrl } from "./format";
describe("Tools formatting", () => {
  it("keeps unknown field codes readable through the fallback", () => {
    expect(fieldMessage("FUTURE_CODE")).toBe("UNKNOWN");
    expect(fieldMessage("NOT_CLOSED")).toBe("NOT_CLOSED");
  });
  it("uses the configured public core origin and otherwise keeps the relative path", () => {
    expect(jwksUrl("/.well-known/jwks.json", "https://core.example/base")).toBe(
      "https://core.example/.well-known/jwks.json",
    );
    expect(jwksUrl("/.well-known/jwks.json")).toBe("/.well-known/jwks.json");
  });
});
