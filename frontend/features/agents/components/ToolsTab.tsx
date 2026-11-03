"use client";

import { useTranslations } from "next-intl";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { LineBadge } from "@/components/LineBadge";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Label } from "@/components/ui/Label";
import { Switch } from "@/components/ui/Switch";
import { SOURCE_IDS_FIELD, TOO_MANY_TOOLS_CODE } from "@/features/tools/contract";
import type { MCPServer } from "@/features/tools/mcp/types";
import type { ComposioSettings } from "@/features/tools/composio/types";
import { McpStatus } from "@/features/tools/mcp/McpStatus";
import { fieldMessage } from "@/features/tools/format";
import type { Loaded } from "@/lib/api/loaded";
import type { AgentToolSources, AppSummary } from "@/lib/core/types";
import { KB_TOOL_NAMES } from "@/features/chat/contract";

import type { TabProps } from "./tabs";
import { useAgentToolSources, type SaveToolSources } from "../useAgentToolSources";
import { agentSources, type AgentSource } from "../tool-source";

type Props = TabProps & {
  apps: Loaded<AppSummary[]>;
  mcpServers: Loaded<MCPServer[]>;
  composio: Loaded<ComposioSettings>;
  toolSources: Loaded<AgentToolSources>;
  save?: SaveToolSources;
  onStateChange?: (dirty: boolean, saving: boolean) => void;
};

function AppSources({
  orgId,
  agent,
  apps,
  initial,
  save,
  onStateChange,
}: Pick<Props, "orgId" | "agent" | "save" | "onStateChange"> & {
  apps: AgentSource[];
  initial: AgentToolSources;
}) {
  const t = useTranslations("agents");
  const tf = useTranslations("tools.fields");
  const tc = useTranslations("composio");
  const editor = useAgentToolSources(orgId, agent.id, apps, initial, save);
  useEffect(() => {
    onStateChange?.(editor.dirty, editor.saving);
  }, [editor.dirty, editor.saving, onStateChange]);
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <p
        aria-live="polite"
        className={
          editor.toolCount > editor.maxTools ? "text-destructive text-sm" : "text-muted-foreground text-sm"
        }
      >
        {t(editor.toolCount > editor.maxTools ? "toolsOverCap" : "toolsBudget", {
          count: editor.toolCount,
          max: editor.maxTools,
        })}
      </p>
      <div className="flex flex-col gap-6">
        {(["app", "mcp", "cmp"] as const).map((line) => (
          <section key={line} aria-label={t(sourceTitle[line])}>
            <h3 className="mb-2 font-semibold">
              <LineBadge line={line}>{t(sourceTitle[line])}</LineBadge>
            </h3>
            <div className="divide-border border-border divide-y border-y">
              {apps
                .filter((app) => app.line === line)
                .map((app) => (
                  <div key={app.sourceId} className="flex min-w-0 items-center justify-between gap-4 py-3">
                    <div className="min-w-0 flex-1">
                      <Label
                        htmlFor={`source-${app.sourceId}`}
                        className="flex min-h-11 items-center break-words"
                      >
                        {app.name}
                      </Label>
                      <Link
                        href={app.href}
                        className="text-primary inline-flex min-h-11 items-center text-sm underline underline-offset-4"
                      >
                        {t(sourceSettings[app.line])}
                      </Link>
                      <p className="text-muted-foreground text-xs">
                        {t("toolCount", { count: app.toolCount })}
                      </p>
                      {app.status && (
                        <div id={`status-${app.sourceId}`} className="mt-2">
                          {app.line === "cmp" ? (
                            tc("status." + app.status)
                          ) : (
                            <McpStatus status={app.status as MCPServer["status"]} />
                          )}
                        </div>
                      )}
                    </div>
                    <Label
                      htmlFor={`source-${app.sourceId}`}
                      className="flex size-11 shrink-0 items-center justify-center"
                    >
                      <Switch
                        id={`source-${app.sourceId}`}
                        aria-label={app.name}
                        checked={editor.sourceIds.includes(app.sourceId)}
                        aria-describedby={app.status ? `status-${app.sourceId}` : undefined}
                        disabled={editor.saving || app.disabled}
                        onCheckedChange={() => editor.toggle(app.sourceId)}
                      />
                    </Label>
                  </div>
                ))}
              {apps.every((app) => app.line !== line) && (
                <Button asChild variant="link">
                  <Link href="/tools">{t(sourceAdd[line])}</Link>
                </Button>
              )}
            </div>
          </section>
        ))}
      </div>
      {editor.fields.map((field, index) => (
        <p key={`${field.field}-${index}`} role="alert" className="text-destructive text-sm">
          {field.field === SOURCE_IDS_FIELD && field.code === TOO_MANY_TOOLS_CODE
            ? t("toolsTooMany", { max: editor.maxTools })
            : tf(fieldMessage(field.code))}
        </p>
      ))}
      {apps.length > 0 && (
        <div className="flex flex-wrap gap-3">
          <Button pending={editor.saving} disabled={!editor.canSave} onClick={() => void editor.persist()}>
            {t("saveTools")}
          </Button>
          <Button variant="outline" disabled={!editor.dirty || editor.saving} onClick={editor.discard}>
            {t("discard")}
          </Button>
        </div>
      )}
    </div>
  );
}

const sourceTitle = { app: "appsTitle", mcp: "mcpTitle", cmp: "composioTitle" } as const;
const sourceSettings = { app: "appSettings", mcp: "serverSettings", cmp: "composioSettings" } as const;
const sourceAdd = { app: "addApp", mcp: "addMcp", cmp: "addComposio" } as const;

function AppsSection({ apps, mcpServers, composio, toolSources, ...props }: Props) {
  const t = useTranslations("agents");
  const common = useTranslations("common");
  const router = useRouter();
  const failures = [
    !apps.ok ? { title: t("appsLoadFailed"), ...apps } : null,
    !mcpServers.ok ? { title: t("mcpLoadFailed"), ...mcpServers } : null,
    !composio.ok ? { title: t("composioLoadFailed"), ...composio } : null,
    !toolSources.ok ? { title: t("sourcesLoadFailed"), ...toolSources } : null,
  ].filter((failure) => failure !== null);
  return (
    <SettingsSection title={t("sourcesTitle")} hint={t("sourcesHint")}>
      {failures.length > 0 ? (
        <div className="flex flex-col gap-3">
          {failures.map((failure) => (
            <InlineAlert key={failure.title} title={failure.title}>
              {failure.requestId && (
                <p className="tabular text-xs break-all">
                  {common("requestIdLabel")}: {failure.requestId}
                </p>
              )}
            </InlineAlert>
          ))}
          <Button variant="outline" className="self-start" onClick={() => router.refresh()}>
            {common("retry")}
          </Button>
        </div>
      ) : (
        apps.ok &&
        mcpServers.ok &&
        composio.ok &&
        toolSources.ok && (
          <AppSources
            {...props}
            apps={agentSources(apps.data, mcpServers.data, composio.data)}
            initial={toolSources.data}
          />
        )
      )}
    </SettingsSection>
  );
}

const toolKey = {
  kb_search: "toolKbSearch",
  kb_outline: "toolKbOutline",
  kb_read_section: "toolKbReadSection",
  kb_list_documents: "toolKbListDocuments",
} as const;

export function ToolsTab(props: Props) {
  const { agent } = props;
  const t = useTranslations("agents");
  return (
    <>
      <SettingsSection title={t("tabTools")} hint={t("toolsReadOnlyHint")}>
        <div className="flex flex-col gap-3">
          <div>
            <LineBadge line="kb">{agent.kbName || t("kbUnknown")}</LineBadge>
          </div>
          {agent.kbMissing ? (
            // R8: a run of this Agent has no kb_* tools, so the tab does not offer them.
            <p className="text-muted-foreground text-sm">{t("toolsNeedKb")}</p>
          ) : (
            <ul className="border-border divide-border divide-y rounded-sm border">
              {KB_TOOL_NAMES.map((name) => (
                <li key={name} className="flex min-h-11 items-center justify-between gap-4 px-3 py-3 text-sm">
                  <span className="min-w-0">
                    <span className="block font-medium">{t(toolKey[name])}</span>
                    <code className="tabular text-muted-foreground text-xs">{name}</code>
                  </span>
                  <span className="text-muted-foreground shrink-0 text-xs">{t("policyAuto")}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </SettingsSection>
      <AppsSection {...props} />
    </>
  );
}
