import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import { TOOLS_PATHS } from "../contract";
import type { MCPServer, MCPServerCreate, MCPServerSecret, MCPTestResult, MCPOAuthStart } from "./types";
export const createMcpServer = (orgId: string, input: MCPServerCreate, locale: Locale) =>
  apiFetch<MCPServer>(TOOLS_PATHS.mcpServers(orgId), { method: "POST", body: JSON.stringify(input), locale });
export const testMcpServer = (orgId: string, id: string, locale: Locale) =>
  apiFetch<MCPTestResult>(TOOLS_PATHS.mcpTest(orgId, id), { method: "POST", locale });
export const refreshMcpServer = (orgId: string, id: string, locale: Locale) =>
  apiFetch<MCPServer>(TOOLS_PATHS.mcpRefresh(orgId, id), { method: "POST", locale });
export async function deleteMcpServer(orgId: string, id: string, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.mcpServer(orgId, id), { method: "DELETE", locale });
}
export async function putMcpSecret(
  orgId: string,
  id: string,
  input: MCPServerSecret,
  locale: Locale,
): Promise<void> {
  await apiFetch(TOOLS_PATHS.mcpSecret(orgId, id), { method: "PUT", body: JSON.stringify(input), locale });
}
export const startMcpOAuth = (orgId: string, id: string, locale: Locale) =>
  apiFetch<MCPOAuthStart>(TOOLS_PATHS.mcpOAuth(orgId, id), { method: "POST", locale });
