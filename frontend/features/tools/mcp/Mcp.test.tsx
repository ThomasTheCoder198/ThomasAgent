import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { McpStatus } from "./McpStatus";
import { McpSecretDialog } from "./McpSecretDialog";
import { McpServerDetail } from "./McpServerDetail";
import { AddMcpServerDialog } from "./AddMcpServerDialog";
import type { MCPServer } from "./types";
const mocks = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  secret: vi.fn(),
  create: vi.fn(),
  refresh: vi.fn(),
  push: vi.fn(),
  test: vi.fn(),
  discover: vi.fn(),
  oauth: vi.fn(),
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: mocks.refresh, push: mocks.push, replace: vi.fn() }),
}));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));
vi.mock("./api", () => ({
  putMcpSecret: mocks.secret,
  createMcpServer: mocks.create,
  testMcpServer: mocks.test,
  refreshMcpServer: mocks.discover,
  startMcpOAuth: mocks.oauth,
}));
const server: MCPServer = {
  id: "s1",
  sourceId: "src1",
  name: "Notes",
  slug: "notes",
  url: "https://notes.example/mcp",
  transport: "streamable_http",
  authKind: "header",
  headerName: "Authorization",
  hasSecret: true,
  status: "unknown",
  lastErrorCode: "",
  lastCheckedAt: null,
  toolCount: 0,
  createdAt: "2026-11-02T00:00:00Z",
  updatedAt: "2026-11-02T00:00:00Z",
  tools: [],
};
function show(child: React.ReactNode) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {child}
    </NextIntlClientProvider>,
  );
}
describe("MCP controls", () => {
  beforeEach(() => vi.clearAllMocks());
  it.each([
    ["auth_required", "Reconnect"],
    ["ok", "Reconnect"],
    ["unknown", "Connect"],
  ] as const)("labels OAuth %s using auth kind and status when hasSecret is false", (status, label) => {
    show(<McpServerDetail orgId="o1" server={{ ...server, authKind: "oauth", hasSecret: false, status }} />);
    expect(screen.getByRole("button", { name: label })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Replace secret" })).not.toBeInTheDocument();
  });
  it("tests connection and refreshes definitions with separate feedback", async () => {
    mocks.test.mockResolvedValue({ ok: true, toolCount: 2 });
    mocks.discover.mockResolvedValue(server);
    show(<McpServerDetail orgId="o1" server={server} />);
    await userEvent.click(screen.getByRole("button", { name: "Test connection" }));
    await waitFor(() => expect(mocks.test).toHaveBeenCalledWith("o1", "s1", "en"));
    expect(mocks.success).toHaveBeenCalledWith("Connection successful · 2 tools available");
    await userEvent.click(screen.getByRole("button", { name: "Refresh tools" }));
    await waitFor(() => expect(mocks.discover).toHaveBeenCalledWith("o1", "s1", "en"));
    expect(mocks.success).toHaveBeenCalledWith("Tools refreshed");
  });
  it("reports a failed connection without a success toast", async () => {
    mocks.test.mockResolvedValue({ ok: false, toolCount: 0, errorCode: "MCP_AUTH_REQUIRED" });
    show(<McpServerDetail orgId="o1" server={server} />);
    await userEvent.click(screen.getByRole("button", { name: "Test connection" }));
    await waitFor(() =>
      expect(mocks.error).toHaveBeenCalledWith(expect.objectContaining({ code: "MCP_AUTH_REQUIRED" })),
    );
    expect(mocks.success).not.toHaveBeenCalled();
  });
  it("preserves a rejected draft with inline field errors", async () => {
    const user = userEvent.setup();
    const { ApiError } = await import("@/lib/api/client");
    mocks.create.mockRejectedValue(
      new ApiError("VALIDATION_FAILED", "Invalid", 400, { fields: [{ field: "slug", code: "DUPLICATE" }] }),
    );
    show(<AddMcpServerDialog orgId="o1" />);
    await userEvent.click(screen.getByRole("button", { name: "Add MCP server" }));
    await userEvent.type(screen.getByLabelText("Name"), "Notes");
    await user.click(screen.getByLabelText("Server URL"));
    await user.paste("https://notes.example");
    await userEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("slug");
    expect(screen.getByLabelText("Name")).toHaveValue("Notes");
    expect(screen.getByLabelText("Server URL")).toHaveValue("https://notes.example");
  });
  it.each([
    ["ok", "Connected"],
    ["unreachable", "Unreachable"],
    ["auth_required", "Authentication required"],
    ["unknown", "Not checked"],
    ["error", "Connection error"],
  ] as const)("labels %s without relying on colour", (status, label) => {
    show(<McpStatus status={status} />);
    expect(screen.getByText(label)).toBeInTheDocument();
  });
  it("keeps stored secrets write-only and clears the submitted draft", async () => {
    mocks.secret.mockResolvedValue(undefined);
    show(<McpSecretDialog orgId="o1" server={server} />);
    await userEvent.click(screen.getByRole("button", { name: "Replace secret" }));
    const input = screen.getByLabelText("Header value");
    expect(input).toHaveAttribute("type", "password");
    expect(input).toHaveValue("");
    await userEvent.type(input, "throwaway-secret");
    await userEvent.click(screen.getByRole("button", { name: "Save secret" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(mocks.secret).toHaveBeenCalledWith("o1", "s1", { value: "throwaway-secret" }, "en");
    await userEvent.click(screen.getByRole("button", { name: "Replace secret" }));
    expect(screen.getByLabelText("Header value")).toHaveValue("");
    expect(screen.queryByText("throwaway-secret")).not.toBeInTheDocument();
  });
  it.each(["ok", "error"] as const)("announces OAuth return %s", async (oauth) => {
    show(<McpServerDetail orgId="o1" server={{ ...server, authKind: "oauth" }} oauth={oauth} />);
    await waitFor(() => expect(oauth === "ok" ? mocks.success : mocks.error).toHaveBeenCalled());
  });
  it("suggests a slug but preserves a manual slug and validates the URL", async () => {
    show(<AddMcpServerDialog orgId="o1" />);
    await userEvent.click(screen.getByRole("button", { name: "Add MCP server" }));
    await userEvent.type(screen.getByLabelText("Name"), "Notes Server");
    expect(screen.getByLabelText("Slug")).toHaveValue("notesserver");
    await userEvent.clear(screen.getByLabelText("Slug"));
    await userEvent.type(screen.getByLabelText("Slug"), "mine");
    await userEvent.type(screen.getByLabelText("Name"), " new");
    expect(screen.getByLabelText("Slug")).toHaveValue("mine");
    await userEvent.type(screen.getByLabelText("Server URL"), "ftp://notes.example");
    await userEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(mocks.create).not.toHaveBeenCalled();
  });
});
