import type { IncomingMessage, ServerResponse } from "node:http";
import { describe, expect, it } from "vitest";

import { googleStart, providers } from "./auth.ts";

function run(handler: (req: IncomingMessage, res: ServerResponse) => void) {
  const out = { status: 0, headers: {} as Record<string, string>, body: "" };
  const res = {
    writeHead: (status: number, headers?: Record<string, string>) => {
      out.status = status;
      out.headers = headers ?? {};
    },
    end: (body?: string) => {
      out.body = body ?? "";
    },
  } as unknown as ServerResponse;
  handler({ headers: {} } as IncomingMessage, res);
  return out;
}

describe("mock core Google sign-in", () => {
  it("reports Google as configured by default", () => {
    expect(JSON.parse(run(providers).body).data).toEqual({ google: true });
  });

  it("sends the start route back to the login page with the not-invited code", () => {
    const out = run(googleStart);
    expect(out.status).toBe(302);
    expect(out.headers.Location).toMatch(/\/login\?error=AUTH_NOT_INVITED$/);
  });
});
