import { IncomingMessage, ServerResponse } from "node:http";
import { Socket } from "node:net";
import { describe, expect, it, vi } from "vitest";

import { ErrorCode } from "@/lib/errors/codes.gen";

const fieldError = vi.hoisted(() => vi.fn());
vi.mock("./http.ts", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./http.ts")>()),
  sendFieldError: fieldError,
}));

import { deleteRole, putRole } from "./registry";

describe("mock role validation", () => {
  it("accepts clearing vision", () => {
    const req = new IncomingMessage(new Socket());
    const res = new ServerResponse(req);
    fieldError.mockClear();
    deleteRole({ req, res }, "vision");
    expect(fieldError).not.toHaveBeenCalled();
    expect(res.statusCode).toBe(204);
  });

  it.each(["embedding", "rerank", "eval_judge", "unknown"])("rejects %s", async (role) => {
    const req = new IncomingMessage(new Socket());
    const res = new ServerResponse(req);
    fieldError.mockClear();
    await putRole(req, res, role);
    expect(fieldError).toHaveBeenCalledWith(req, res, ErrorCode.VALIDATION_FAILED, [
      { field: "role", code: "INVALID" },
    ]);
    fieldError.mockClear();
    deleteRole({ req, res }, role);
    expect(fieldError).toHaveBeenCalledWith(req, res, ErrorCode.VALIDATION_FAILED, [
      { field: "role", code: "INVALID" },
    ]);
  });
});
