import type { components } from "@/lib/core/api.gen";
export type MCPServer = components["schemas"]["MCPServer"] & { tools?: components["schemas"]["Tool"][] };
export type MCPServerCreate = components["schemas"]["MCPServerCreate"];
export type MCPServerSecret = components["schemas"]["MCPServerSecret"];
export type MCPTestResult = components["schemas"]["MCPTestResult"];
export type MCPOAuthStart = components["schemas"]["MCPOAuthStart"];
