import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { chatModelOverride } from "@/features/agents/contract";
import { listAgents } from "@/features/agents/server";
import { getMe } from "@/features/auth/session";
import { ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { getCurrentOrg } from "@/features/orgs/server";
import type { Agent } from "@/lib/core/types";

import { getAccess } from "@/lib/permissions/server";

import { ChatSurface } from "./ChatSurface";
import { conversationRoute } from "@/features/orgs/contract";
import type { ConversationDetail } from "./contract";
import { MEMBER_MODEL_CHOICE } from "./model-choice";
import { scopeOfAgent } from "./scope";
import { viewOnlyOf } from "./view-only";
import { getConversation, getModelChoice } from "./server";

/**
 * What the surface starts from. A stored conversation is bound to its Agent (R12) and offers no Agent picker; a new
 * one starts on the org's first Agent.
 */
function startOf(conversation: ConversationDetail | null, agents: Agent[], newTitle: string) {
  if (conversation) {
    return {
      initialMessages: conversation.messages,
      lastRun: conversation.lastRun,
      title: conversation.title,
      scope: conversation.scope,
      agents: [],
    };
  }
  return {
    initialMessages: [],
    lastRun: null,
    title: newTitle,
    scope: agents[0] ? scopeOfAgent(agents[0]) : null,
    agents,
  };
}

/** Agent id -> the model its own `chat.default` override pins; Agents without an override follow the org role. */
function agentChatModels(agents: Agent[]): Record<string, string> {
  const pinned: Record<string, string> = {};
  for (const agent of agents) {
    const id = chatModelOverride(agent);
    if (id) pinned[agent.id] = id;
  }
  return pinned;
}

async function modelsFor(orgId: string, isAdmin: boolean, agents: Agent[]) {
  if (!isAdmin) return { agentModels: {}, modelChoice: MEMBER_MODEL_CHOICE };
  const agentModels = agentChatModels(agents);
  return { agentModels, modelChoice: await getModelChoice(orgId, Object.values(agentModels)) };
}

/** Agent id -> its default chat model's name, for the label a member sees in place of the picker. */
function modelLabelsOf(agents: Agent[]): Record<string, string> {
  const labels: Record<string, string> = {};
  for (const agent of agents) {
    const name = agent.effectiveChatModel?.displayName;
    if (name) labels[agent.id] = name;
  }
  return labels;
}

/** Server half of a chat route: resolves the org, loads what core knows, then hands over to the stream. */
export async function ChatPage({
  chatId,
  requireExisting = false,
  fresh = false,
}: {
  chatId: string;
  requireExisting?: boolean;
  /** The id was minted by this request, so core cannot have stored it: skip the read that would only 404 (and log a WARN). */
  fresh?: boolean;
}) {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />; // a 5xx is not "no organization" (frontend rule 9)
  if (!org) return <NoOrgState />;
  const [t, conversation, agents, access, me] = await Promise.all([
    getTranslations("shell"),
    fresh ? null : getConversation(org.id, chatId),
    listAgents(org.id),
    getAccess(org.id),
    getMe(),
  ]);
  if (requireExisting && !conversation) notFound();
  if (!agents.ok) return <ServiceUnavailable requestId={agents.requestId} />;
  const { agentModels, modelChoice } = await modelsFor(org.id, access.isPlatformAdmin, agents.data);
  const start = startOf(conversation, agents.data, t("newChat"));
  return (
    <ChatSurface
      key={chatId}
      orgId={org.id}
      chatId={chatId}
      {...start}
      modelChoice={modelChoice}
      viewOnly={viewOnlyOf(conversation, me.user.id)}
      agentModelLabels={access.isPlatformAdmin ? undefined : modelLabelsOf(agents.data)}
      agentModels={agentModels}
      conversationPath={conversationRoute(chatId)}
    />
  );
}
