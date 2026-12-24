"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { combineSaveParts, type SavePart } from "./combine-save";

import { SaveBar } from "@/components/ui/SaveBar";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { KB_TOOL_NAMES } from "@/features/chat/contract";
import { DEFAULT_CHAT_ROLE } from "@/features/registry/types";
import { loadedOr } from "@/lib/api/loaded";
import { useAccess, useCan } from "@/lib/permissions/useCan";

import { AgentHeader } from "./components/AgentHeader";
import { ModelsTab } from "./components/ModelsTab";
import { visibleAgentTabs } from "./tab-access";
import { isAgentTab, TAB_QUERY_KEY, type AgentTab } from "./tab-ids";
import { KnowledgeTab } from "./components/KnowledgeTab";
import { InstructionsTab, OverviewTab, type TabProps } from "./components/tabs";
import type { AgentDraft } from "./draft";
import { ToolsTab } from "./components/ToolsTab";
import { McpTab } from "@/features/mcpserver/components/McpTab";
import { WidgetTab } from "@/features/widget/components/WidgetTab";
import type { AgentPageData } from "./server";
import { useAgentEditor } from "./useAgentEditor";
import { useToolSourceNavigation } from "./useToolSourceNavigation";

const tabKey = {
  overview: "tabOverview",
  instructions: "tabInstructions",
  knowledge: "tabKnowledge",
  tools: "tabTools",
  models: "tabModels",
  widget: "tabWidget",
  mcp: "tabMcp",
} as const;

type Props = AgentPageData & { initialTab: AgentTab };

type HeaderInput = Omit<Props, "initialTab"> & { draft: AgentDraft };

/** The KB list's name for the draft's KB, or its stored name while the draft keeps that binding. */
function kbNameOf({ agent, draft, knowledgeBases }: HeaderInput): string {
  const listed = loadedOr(knowledgeBases, []).find((k) => k.id === draft.kbId)?.name;
  if (listed) return listed;
  return draft.kbId === agent.kbId ? agent.kbName : "";
}

/** The model the Agent's `chat.default` resolves to: its own override, else what the org's role resolves to. */
function chatModelIdOf({ draft, roles }: HeaderInput): string | undefined {
  const inherited = loadedOr(roles, []).find((r) => r.role === DEFAULT_CHAT_ROLE)?.effectiveModelId;
  return draft.overrides[DEFAULT_CHAT_ROLE] ?? inherited ?? undefined;
}

/** What the header shows, computed from the draft so it updates live while the owner edits. */
function headerFacts(input: HeaderInput) {
  const { agent, draft, models } = input;
  const chatModelId = chatModelIdOf(input);
  return {
    // A blank draft name keeps the stored name in the header; the field itself shows the error.
    name: draft.name.trim() || agent.name,
    description: draft.description,
    kbName: kbNameOf(input),
    lines: ["kb"] as const,
    toolCount: KB_TOOL_NAMES.length,
    kbMissing: agent.kbMissing === true,
    model: loadedOr(models, []).find((m) => m.id === chatModelId)?.displayName ?? "",
  };
}

type BodyProps = TabProps &
  Pick<Props, "knowledgeBases" | "models" | "roles" | "toolSources" | "widget"> & {
    tab: AgentTab;
    onStateChange: (dirty: boolean, saving: boolean) => void;
    onSavePart: (part: SavePart | null) => void;
  };

function TabBody({
  tab,
  knowledgeBases,
  models,
  roles,
  toolSources,
  widget,
  onStateChange,
  onSavePart,
  ...tabProps
}: BodyProps) {
  if (tab === "instructions") return <InstructionsTab {...tabProps} />;
  if (tab === "knowledge") return <KnowledgeTab {...tabProps} knowledgeBases={knowledgeBases} />;
  if (tab === "tools")
    return (
      <ToolsTab
        {...tabProps}
        toolSources={toolSources}
        onStateChange={onStateChange}
        onSavePart={onSavePart}
      />
    );
  if (tab === "widget")
    return (
      <WidgetTab
        orgId={tabProps.orgId}
        agentId={tabProps.agent.id}
        agentName={tabProps.agent.name}
        widget={widget}
        onStateChange={onStateChange}
      />
    );
  if (tab === "mcp")
    return <McpTab orgId={tabProps.orgId} agentId={tabProps.agent.id} agentName={tabProps.agent.name} />;
  if (tab === "models") return <ModelsTab {...tabProps} models={models} roles={roles} />;
  return <OverviewTab {...tabProps} />;
}

/** The Agent's header, its settings tabs, and the save bar; edits stay local until one PATCH saves them. */
export function AgentSettings({
  orgId,
  agent: initial,
  knowledgeBases,
  models,
  roles,
  toolSources,
  widget,
  initialTab,
}: Props) {
  const t = useTranslations("agents");
  const tabs = visibleAgentTabs(useAccess());
  // Without agents.update the profile is shown as it is stored: no Save bar, and the fields cannot be edited.
  const canUpdate = useCan("agents.update");
  const editor = useAgentEditor(orgId, initial);
  const { agent, draft, update } = editor;
  const [tab, setTab] = useState<AgentTab>(initialTab);
  const navigation = useToolSourceNavigation();
  // The Tools tab's source edits are a second resource on the same page: they join the profile in the one bar.
  const [sources, setSources] = useState<SavePart | null>(null);
  const bar = combineSaveParts([
    {
      dirty: editor.dirty,
      canSave: editor.canSave,
      saving: editor.saving,
      persist: editor.persist,
      discard: editor.discard,
    },
    ...(sources ? [sources] : []),
  ]);

  function selectTab(next: string) {
    if (!isAgentTab(next)) return;
    navigation.navigate(() => {
      setTab(next);
      navigation.onStateChange(false, false);
      // Keep the tab in the URL so a reload or a shared link lands on the same section.
      window.history.replaceState(null, "", `?${new URLSearchParams({ [TAB_QUERY_KEY]: next })}`);
    });
  }

  return (
    <Tabs value={tab} onValueChange={selectTab} className="min-h-full gap-0">
      <AgentHeader
        {...headerFacts({
          orgId,
          agent,
          draft,
          knowledgeBases,
          models,
          roles,
          toolSources,
          widget,
        })}
      />
      <div className="bg-background sticky top-0 z-10">
        <div className="mx-auto w-full max-w-5xl px-4 md:px-6 lg:px-8">
          <TabsList aria-label={t("tabsLabel")}>
            {tabs.map((id) => (
              <TabsTrigger key={id} value={id}>
                {t(tabKey[id])}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
      </div>
      <TabsContent
        key={tab}
        value={tab}
        className="mx-auto w-full max-w-5xl flex-1 px-4 pt-6 pb-28 outline-none md:px-6 lg:px-8"
      >
        {/* Disabling the whole fieldset while saving keeps the draft identical to what was sent. */}
        <fieldset disabled={editor.saving || !canUpdate} className="contents">
          <TabBody
            tab={tab}
            orgId={orgId}
            agent={agent}
            draft={draft}
            update={update}
            errors={editor.errors}
            knowledgeBases={knowledgeBases}
            models={models}
            roles={roles}
            toolSources={toolSources}
            widget={widget}
            onStateChange={navigation.onStateChange}
            onSavePart={setSources}
          />
        </fieldset>
      </TabsContent>
      {canUpdate && (
        <SaveBar
          dirty={bar.dirty}
          canSave={bar.canSave}
          errorMessage={editor.errors.name ? t("nameRequired") : undefined}
          saving={bar.saving}
          onSave={() => void bar.save()}
          onDiscard={bar.discard}
        />
      )}
      {navigation.dialog}
    </Tabs>
  );
}
