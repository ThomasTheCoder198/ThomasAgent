"use client";

import Link from "next/link";
import { ChatOrgContext } from "./ChatOrgContext";
import { ChatReadOnlyContext } from "./ChatReadOnlyContext";
import { useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/Button";
import { AttachmentPreviewContext } from "@/features/attachments/preview";
import { useAttachmentProblems } from "@/features/attachments/useAttachmentProblems";
import { useAttachmentQueue, type AttachmentItem } from "@/features/attachments/useAttachmentQueue";
import {
  useConversationAttachments,
  type ConversationAttachments,
} from "@/features/attachments/useConversationAttachments";
import { BudgetNotice } from "@/features/budget/BudgetNotice";
import { EmptyState } from "@/features/shell/EmptyState";
import type { ModelChoice } from "@/features/registry/types";
import { cn } from "@/lib/cn";
import type { Agent, RunSummary } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { AGENTS_ROUTE } from "@/features/agents/contract";

import { AssistantMessage, PendingReply, UserMessage } from "./components/AssistantMessage";
import { ChatHeader } from "./components/ChatHeader";
import { HeroIntro, heroStep, heroStyle, HeroSources } from "./components/ChatHero";
import { Composer } from "./components/Composer";
import { RunNotice } from "./components/RunNotice";
import { ViewOnlyNotice } from "./components/ViewOnlyNotice";
import type { ChatMessage, ChatScope } from "./contract";
import { EvidencePanel } from "./evidence/EvidencePanel";
import type { RunView } from "./run-view";
import { scopeOfAgent } from "./scope";
import { contextRatio, useChatSession } from "./useChatSession";
import { useEvidence } from "./useEvidence";
import { useStickToBottom } from "./useStickToBottom";
import { useAgentToolCount } from "./useAgentToolCount";
import { useConversationTitle } from "./useConversationTitle";
import type { ViewOnly } from "./view-only";

export type ChatSurfaceProps = {
  orgId: string;
  chatId: string;
  initialMessages: ChatMessage[];
  /** The stored conversation's latest run (W7): a stopped, failed or still-running one gets its own notice. */
  lastRun?: RunSummary | null;
  title: string;
  /** The org's Agents a new chat can start on; empty for a stored conversation, which stays bound to its Agent (R12). */
  agents: Agent[];
  scope: ChatScope | null;
  modelChoice: ModelChoice;
  /** Agent id -> its `chat.default` override, for the Agents that have one (FB-20). */
  agentModels?: Record<string, string>;
  /** The route the conversation gets once its first message is sent. */
  conversationPath: string;
  /** Set when the viewer did not start this conversation: it is read-only, with no composer or run controls. */
  viewOnly?: ViewOnly;
  /** Agent id -> the label of its default chat model, shown to a member in place of the model picker (D11). */
  agentModelLabels?: Record<string, string>;
};

/** The label of the scoped Agent's default model, if the page loaded one (members only). */
const modelLabelOf = (labels: Record<string, string> | undefined, scope: ChatScope | null) =>
  scope ? labels?.[scope.agent.id] : undefined;

/** Thread, hero and composer share one centred 768px column; gutters are 16px on phones, 24px from md. */
const CHAT_COLUMN = "mx-auto w-full max-w-3xl px-4 md:px-6";

type Session = ReturnType<typeof useChatSession>;
type Evidence = ReturnType<typeof useEvidence>;

function Thread({
  session,
  evidence,
  stored,
  readOnly,
}: {
  session: Session;
  evidence: Evidence;
  stored: ConversationAttachments;
  readOnly: boolean;
}) {
  const { messages, busy, status, notice } = session;
  const lastIndex = messages.length - 1;
  const awaitingFirstChunk = status === "submitted" && messages.at(-1)?.role === "user";
  return (
    <div className={cn(CHAT_COLUMN, "pt-8")}>
      {messages.map((message, index) =>
        message.role === "user" ? (
          <UserMessage key={message.id} message={message} attachments={stored} />
        ) : (
          <AssistantMessage
            key={message.id}
            message={message}
            streaming={busy && index === lastIndex}
            selectedCitation={evidence.selectedFor(message.id)}
            onCite={(n, block) => evidence.cite(message.id, n, block)}
            onDecide={session.decide}
            lastRunStatus={index === lastIndex ? session.lastRunStatus : undefined}
            historical={index < lastIndex}
            onInspect={() => evidence.inspect(message.id)}
            // The notice below already offers the retry after a stopped, failed or dropped run.
            onRegenerate={
              !readOnly && index === lastIndex && status === "ready" && !notice && !session.approvalPending
                ? session.retry
                : undefined
            }
          />
        ),
      )}
      {awaitingFirstChunk && <PendingReply />}
      {notice && <RunNotice notice={notice} onRetry={readOnly ? undefined : session.retry} />}
    </div>
  );
}

/** A new chat needs an Agent to answer it; with none in the org there is nothing to send to. */
function NoAgent() {
  const t = useTranslations("chat");
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto">
      <EmptyState level="h2" line="model" title={t("noAgentTitle")} body={t("noAgentBody")}>
        <Button asChild>
          <Link href={AGENTS_ROUTE}>{t("noAgentAction")}</Link>
        </Button>
      </EmptyState>
    </div>
  );
}

/** The latest run's view, and the one the evidence panel points at (the picked message, else the latest). */
function viewsOf(session: Session, evidence: Evidence) {
  const lastAssistant = session.messages.findLast((m) => m.role === "assistant");
  const lastView = lastAssistant ? session.views.get(lastAssistant.id) : undefined;
  const panelView = evidence.messageId ? session.views.get(evidence.messageId) : lastView;
  // The inspector keeps its live station table only for the run that is streaming right now.
  return { lastView, panelView, live: session.busy && panelView === lastView };
}

type BodyProps = {
  orgId: string;
  chatId: string;
  session: Session;
  stored: ConversationAttachments;
  evidence: Evidence;
  lastView: RunView | undefined;
  scope: ChatScope | null;
  modelChoice: ModelChoice;
  viewOnly: ViewOnly | undefined;
  modelLabel: string | undefined;
};

/**
 * The composer's attachment tray. Attachments belong to the conversation, not the Agent, so changing the Agent of a
 * new chat keeps it. A send takes the tray; a send core refuses before storing it (budget, attachments) gets the
 * chips back with the text.
 */
function useComposerAttachments(
  orgId: string,
  chatId: string,
  session: Session,
  stored: ConversationAttachments,
) {
  const notify = useNotify();
  const onProblems = useAttachmentProblems();
  const queue = useAttachmentQueue({
    orgId,
    conversationId: chatId,
    storedCount: stored.count,
    onProblems,
    onError: notify.error,
  });
  const taken = useRef<AttachmentItem[]>([]);
  const refusal = session.refusal;
  const { restore } = queue;
  useEffect(() => {
    if (!refusal) return;
    restore(taken.current, refusal.code);
    taken.current = [];
    // Only a new refusal restores; `restore` changes identity every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refusal?.key]);

  function send(text: string) {
    const { parts, snapshot } = queue.take();
    taken.current = snapshot;
    stored.remember(snapshot.flatMap((item) => (item.attachment ? [item.attachment] : [])));
    session.send(text, parts);
  }

  const readyCount = queue.items.filter((item) => item.state === "ready").length;
  return { composer: { ...queue, readyCount }, send };
}

/**
 * The hero (empty thread) or the thread, with the composer between them. The composer keeps one place in the
 * tree and only changes its layout, so its focus survives the first send.
 * Empty: from md the hero, composer and source chips gather in the vertical middle; below md the hero
 * takes the top and the composer stays docked at the bottom so the keyboard never covers it.
 */
function ChatBody({
  orgId,
  chatId,
  session,
  stored,
  evidence,
  lastView,
  scope,
  modelChoice,
  viewOnly,
  modelLabel,
}: BodyProps) {
  const toolCount = useAgentToolCount(orgId, scope?.agent.id);
  const threadRef = useStickToBottom<HTMLDivElement>(session.messages);
  const fieldRef = useRef<HTMLTextAreaElement>(null);
  const empty = session.messages.length === 0;
  const files = useComposerAttachments(orgId, chatId, session, stored);
  return (
    <div
      className={cn("flex min-h-0 flex-1 flex-col", empty && "overflow-y-auto md:justify-center md:pb-12")}
    >
      {empty ? (
        <HeroIntro className="order-1 pt-8 pb-6 md:pb-8" />
      ) : (
        <div ref={threadRef} className="min-h-0 flex-1 overflow-y-auto [overflow-anchor:none]">
          <Thread session={session} evidence={evidence} stored={stored} readOnly={viewOnly !== undefined} />
        </div>
      )}
      <div
        // The composer keeps its place in the tree, so only the hero's entrance fades it in (3rd step).
        style={empty ? heroStyle(heroStep.composer) : undefined}
        className={cn(
          CHAT_COLUMN,
          "shrink-0 pb-[max(1rem,env(safe-area-inset-bottom))]",
          empty && "animate-rise order-3 md:order-2",
        )}
      >
        {viewOnly ? (
          <ViewOnlyNotice viewOnly={viewOnly} />
        ) : (
          <>
            {session.budget && (
              <BudgetNotice
                details={session.budget.details}
                orgId={session.budget.orgId}
                onRaised={session.budget.onRaised}
                returnFocusRef={fieldRef}
              />
            )}
            <Composer
              busy={session.busy}
              fieldRef={fieldRef}
              blocked={session.budget !== undefined}
              approvalPending={session.approvalPending}
              restore={session.refusal ? { key: session.refusal.key, text: session.refusal.text } : undefined}
              onSend={files.send}
              attachments={files.composer}
              onStop={() => void session.stop()}
              onSteer={(text) => void session.steer(text)}
              canSteer={session.canSteer}
              models={modelChoice.models}
              providerNames={modelChoice.providerNames}
              hasModels={modelChoice.hasModels}
              modelId={session.modelId}
              onModelChange={session.setModelId}
              scope={scope}
              toolCount={toolCount}
              contextRatio={contextRatio(lastView, modelChoice, session.modelId)}
              modelLabel={modelLabel}
            />
          </>
        )}
      </div>
      {empty && <HeroSources className="order-2 pb-4 max-md:mb-auto md:order-3 md:pb-0" />}
    </div>
  );
}

/** The chat route: header, then the body, or the no-Agent state when a new chat has nobody to answer it. */
export function ChatSurface({
  orgId,
  chatId,
  initialMessages,
  lastRun = null,
  title: initialTitle,
  agents,
  scope,
  modelChoice,
  agentModels,
  conversationPath,
  viewOnly,
  agentModelLabels,
}: ChatSurfaceProps) {
  const [agentId, setAgentId] = useState(scope?.agent.id);
  const picked = agents.find((a) => a.id === agentId);
  // A new chat follows the picker; a stored conversation keeps the scope core returned (R12).
  const liveScope = picked ? scopeOfAgent(picked) : scope;
  const [isNew] = useState(initialMessages.length === 0);
  const stored = useConversationAttachments(orgId, chatId, !isNew);
  const session = useChatSession({
    orgId,
    agentId,
    chatId,
    initialMessages,
    initialRun: lastRun,
    modelChoice,
    agentModels,
    conversationPath,
  });
  const title = useConversationTitle({
    orgId,
    chatId,
    initialTitle,
    isNew,
    busy: session.busy,
    ready: session.status === "ready",
    messages: session.messages,
  });
  const evidence = useEvidence(false);
  const { lastView, panelView, live } = viewsOf(session, evidence);
  const noAgent = session.messages.length === 0 && !liveScope;

  return (
    <ChatOrgContext value={orgId}>
      <ChatReadOnlyContext value={viewOnly !== undefined}>
        <AttachmentPreviewContext value={evidence.view}>
          <div className="flex h-full min-h-0">
            <div className="flex min-w-0 flex-1 flex-col">
              <ChatHeader
                title={title}
                agentName={liveScope?.agent.name}
                // A conversation stays bound to its Agent once it has a message, so only the empty chat offers the choice.
                choice={session.messages.length === 0 ? { agents, agentId, onChange: setAgentId } : undefined}
                runId={lastView?.runId}
                onInspect={lastView ? () => evidence.inspect() : undefined}
              />
              {noAgent ? (
                <NoAgent />
              ) : (
                <ChatBody
                  orgId={orgId}
                  chatId={chatId}
                  session={session}
                  stored={stored}
                  evidence={evidence}
                  lastView={lastView}
                  scope={liveScope}
                  modelChoice={modelChoice}
                  viewOnly={viewOnly}
                  modelLabel={modelLabelOf(agentModelLabels, liveScope)}
                />
              )}
            </div>
            <EvidenceDock
              orgId={orgId}
              conversationId={chatId}
              evidence={evidence}
              view={panelView}
              live={live}
              attachmentStatus={stored.statusOf}
            />
          </div>
        </AttachmentPreviewContext>
      </ChatReadOnlyContext>
    </ChatOrgContext>
  );
}

function EvidenceDock({
  orgId,
  conversationId,
  evidence,
  view,
  live,
  attachmentStatus,
}: {
  orgId: string;
  conversationId: string;
  evidence: Evidence;
  view: RunView | undefined;
  live: boolean;
  attachmentStatus: ConversationAttachments["statusOf"];
}) {
  return (
    <EvidencePanel
      orgId={orgId}
      open={evidence.open}
      tab={evidence.tab}
      onTab={evidence.setTab}
      onClose={evidence.close}
      citations={view?.citations ?? []}
      cited={view?.cited ?? []}
      selected={evidence.n}
      selectedBlock={evidence.block}
      onSelect={evidence.selectInMessage}
      conversationId={conversationId}
      target={evidence.target}
      stations={view?.stations ?? []}
      usage={view?.usage}
      runId={view?.runId}
      live={live}
      attachmentStatus={attachmentStatus}
    />
  );
}
