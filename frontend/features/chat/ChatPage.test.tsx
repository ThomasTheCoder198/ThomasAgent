import { beforeEach, describe, expect, it, vi } from "vitest";

const current = vi.hoisted(() => ({ value: { org: null, orgs: [], failed: false } as unknown }));
vi.mock("next-intl/server", () => ({ getTranslations: async () => (key: string) => key }));
vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: async () => current.value }));
vi.mock("@/features/agents/server", () => ({ listAgents: vi.fn() }));
vi.mock("@/features/auth/session", () => ({ getMe: async () => ({ user: { id: "u-me" } }) }));
vi.mock("./server", () => ({ getConversation: vi.fn(), getModelChoice: vi.fn() }));

import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { listAgents } from "@/features/agents/server";

import { getConversation, getModelChoice } from "./server";

import { ChatPage } from "./ChatPage";

describe("ChatPage org states", () => {
  it("shows the retryable service error when the org list failed", async () => {
    current.value = { org: null, orgs: [], failed: true };
    expect((await ChatPage({ chatId: "c1" })).type).toBe(ServiceUnavailable);
  });

  it("shows the no-org state only when the user really has no org", async () => {
    current.value = { org: null, orgs: [], failed: false };
    expect((await ChatPage({ chatId: "c1" })).type).toBe(NoOrgState);
  });

  it("shows the Agent API failure and its request id instead of an empty composer", async () => {
    current.value = { org: { id: "org-a" }, orgs: [], failed: false };
    vi.mocked(getConversation).mockResolvedValue(null);
    vi.mocked(getModelChoice).mockResolvedValue({} as Awaited<ReturnType<typeof getModelChoice>>);
    vi.mocked(listAgents).mockResolvedValue({
      ok: false,
      message: "Agent API unavailable",
      requestId: "req_agent-failure",
    });

    const page = await ChatPage({ chatId: "c1" });
    expect(page.type).toBe(ServiceUnavailable);
    expect(page.props.requestId).toBe("req_agent-failure");
  });

  describe("the conversation read", () => {
    beforeEach(() => {
      current.value = { org: { id: "org-a" }, orgs: [], failed: false };
      vi.mocked(getConversation).mockReset().mockResolvedValue(null);
      vi.mocked(getModelChoice).mockResolvedValue({} as Awaited<ReturnType<typeof getModelChoice>>);
      vi.mocked(listAgents).mockResolvedValue({ ok: true, data: [] } as Awaited<
        ReturnType<typeof listAgents>
      >);
    });

    it("does not ask core for a conversation the new-chat route has just minted", async () => {
      await ChatPage({ chatId: "c-new", fresh: true });
      expect(getConversation).not.toHaveBeenCalled();
    });

    it("reads an existing conversation when it opens a stored id", async () => {
      await ChatPage({ chatId: "c-old", requireExisting: true }).catch(() => undefined);
      expect(getConversation).toHaveBeenCalledWith("org-a", "c-old");
    });
  });

  describe("a member", () => {
    it("reads no model catalog: no models, providers or roles, and the surface gets no model choice", async () => {
      current.value = { org: { id: "org-a" }, orgs: [], failed: false };
      access.current = { isPlatformAdmin: false, permissions: ["chat.use", "agents.read"] };
      vi.mocked(getModelChoice).mockClear();
      vi.mocked(getConversation).mockResolvedValue(null);
      vi.mocked(listAgents).mockResolvedValue({ ok: true, data: [] } as Awaited<
        ReturnType<typeof listAgents>
      >);
      try {
        const page = await ChatPage({ chatId: "c1", fresh: true });
        expect(getModelChoice).not.toHaveBeenCalled();
        expect(page.props.modelChoice).toMatchObject({ hasModels: false, defaultModelId: undefined });
      } finally {
        access.current = { isPlatformAdmin: true, permissions: [] };
      }
    });
  });
});

const access = vi.hoisted(() => ({ current: { isPlatformAdmin: true, permissions: [] as string[] } }));
vi.mock("@/lib/permissions/server", () => ({
  getAccess: async () => access.current,
  requireCan: async () => access.current,
}));
