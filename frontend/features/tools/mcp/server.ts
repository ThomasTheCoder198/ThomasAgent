import "server-only";
import { notFound } from "next/navigation";
import { ApiError } from "@/lib/api/client";
import { serverFetch, serverFetchResult } from "@/lib/api/server";
import { TOOLS_PATHS } from "../contract";
import type { MCPServer } from "./types";
const HTTP_NOT_FOUND = 404;
export const listMcpServers = (orgId: string) =>
  serverFetchResult<MCPServer[]>(TOOLS_PATHS.mcpServers(orgId));
export async function getMcpServer(orgId: string, id: string) {
  try {
    return { ok: true as const, data: await serverFetch<MCPServer>(TOOLS_PATHS.mcpServer(orgId, id)) };
  } catch (error) {
    if (error instanceof ApiError && error.status === HTTP_NOT_FOUND && error.code === "MCP_SERVER_NOT_FOUND")
      notFound();
    if (error instanceof ApiError)
      return { ok: false as const, message: error.message, requestId: error.requestId };
    throw error;
  }
}
