"use client";

import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";

import { LineBadge } from "@/components/LineBadge";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { SearchField } from "@/components/ui/SearchField";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { SettingsSection } from "@/components/ui/SettingsSection";
import { KB_TOOL_NAMES } from "@/features/chat/contract";
import { SOURCE_IDS_FIELD, TOO_MANY_TOOLS_CODE } from "@/features/tools/contract";
import { fieldMessage } from "@/features/tools/format";
import type { Loaded } from "@/lib/api/loaded";
import type { AgentToolSources } from "@/lib/core/types";

import type { SavePart } from "../combine-save";
import { AGENT_SOURCE_SCOPES, AGENT_SOURCES_FILTER_MIN, type AgentSourceScope } from "../contract";
import type { AgentSource, SourceLine } from "../tool-source";
import { EMPTY_SOURCE_COUNTS, SOURCE_LINES, type SourceCounts } from "../source-options";
import { LIST_SEARCH_DEBOUNCE_MS } from "@/lib/pagination";
import { matchesSearch } from "../source-filter";
import { useAgentToolSources, type SaveToolSources } from "../useAgentToolSources";
import { SourceGroup } from "./SourceGroup";
import type { TabProps } from "./tabs";
import { ToolBudget } from "./ToolBudget";

type Props = TabProps & {
  toolSources: Loaded<AgentToolSources>;
  save?: SaveToolSources;
  onStateChange?: (dirty: boolean, saving: boolean) => void;
  /** Hands the page this tab's unsaved sources so its one Save bar covers them with the profile. */
  onSavePart?: (part: SavePart | null) => void;
};

/** Search by name or slug and a scope; shown only once the sources outgrow one page of a group. */
function SourceFilter({
  q,
  onQ,
  scope,
  onScope,
  counts,
}: {
  q: string;
  onQ: (value: string) => void;
  scope: AgentSourceScope;
  onScope: (value: AgentSourceScope) => void;
  counts: Record<AgentSourceScope, number>;
}) {
  const t = useTranslations("agents");
  const common = useTranslations("common");
  return (
    <div className="flex flex-wrap items-center gap-3">
      <SearchField
        framed
        value={q}
        onValueChange={onQ}
        clearLabel={common("clearSearch")}
        aria-label={t("sourcesSearchLabel")}
        placeholder={t("sourcesSearchPlaceholder")}
        className="h-10 min-w-48 flex-1 basis-56 max-md:h-11 [&_input]:h-full [&_input]:max-md:min-h-0"
      />
      <SegmentedChoice
        legend={t("sourcesScopeLabel")}
        hideLegend
        value={scope}
        onChange={onScope}
        options={AGENT_SOURCE_SCOPES.map((value) => ({
          value,
          label: t(`sourcesScope.${value}`, { count: counts[value] }),
        }))}
        className="w-full sm:w-auto"
      />
    </div>
  );
}

/** Publishes this tab's draft to the page's one Save bar. */
function useSavePart(
  editor: ReturnType<typeof useAgentToolSources>,
  onStateChange: Props["onStateChange"],
  onSavePart: Props["onSavePart"],
) {
  useEffect(() => {
    onStateChange?.(editor.dirty, editor.saving);
  }, [editor.dirty, editor.saving, onStateChange]);
  // The page calls persist/discard later, so they read the latest editor; only the flags re-publish the part.
  const live = useRef(editor);
  useEffect(() => {
    live.current = editor;
  });
  const { dirty, canSave, saving } = editor;
  useEffect(() => {
    onSavePart?.({
      dirty,
      canSave,
      saving,
      persist: () => live.current.persist(),
      discard: () => live.current.discard(),
    });
  }, [dirty, canSave, saving, onSavePart]);
  useEffect(() => () => onSavePart?.(null), [onSavePart]);
}

function SourcePicker({
  orgId,
  agent,
  initial,
  save,
  onStateChange,
  onSavePart,
}: Pick<Props, "orgId" | "agent" | "save" | "onStateChange" | "onSavePart"> & { initial: AgentToolSources }) {
  const t = useTranslations("agents");
  const tf = useTranslations("tools.fields");
  const [known, setKnown] = useState<AgentSource[]>([]);
  const editor = useAgentToolSources(orgId, agent.id, known, initial, save);
  useSavePart(editor, onStateChange, onSavePart);
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [scope, setScope] = useState<AgentSourceScope>("all");
  const [counts, setCounts] = useState<Partial<Record<SourceLine, { key: string; counts: SourceCounts }>>>(
    {},
  );
  const [filterable, setFilterable] = useState(false);
  const queryKey = `${search}|${scope}|${editor.savedIds.join(",")}`;
  useEffect(() => {
    const timer = setTimeout(() => setSearch(q.trim()), LIST_SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [q]);
  const receivePage = useCallback(
    (line: SourceLine, rows: AgentSource[], value: SourceCounts) => {
      if (value.all > AGENT_SOURCES_FILTER_MIN) setFilterable(true);
      setKnown((current) => {
        const merged = new Map(current.map((row) => [row.sourceId, row]));
        rows.forEach((row) => merged.set(row.sourceId, row));
        return [...merged.values()];
      });
      setCounts((current) => ({ ...current, [line]: { key: queryKey, counts: value } }));
    },
    [queryKey],
  );
  const totals = SOURCE_LINES.reduce(
    (sum, line) => {
      const value = counts[line]?.key === queryKey ? counts[line].counts : EMPTY_SOURCE_COUNTS;
      return {
        all: sum.all + value.all,
        on: sum.on + value.enabled,
        attention: sum.attention + value.attention,
      };
    },
    { all: 0, on: 0, attention: 0 },
  );
  const isOn = (id: string) => editor.sourceIds.includes(id);
  const isChanged = (id: string) => isOn(id) !== editor.savedIds.includes(id);
  const pinned = known.filter(
    (row) => scope === "on" && isOn(row.sourceId) && isChanged(row.sourceId) && matchesSearch(row, search),
  );
  const settled = SOURCE_LINES.every((line) => counts[line]?.key === queryKey);
  const nothingMatches =
    settled && (search !== "" || scope !== "all") && totals[scope] === 0 && pinned.length === 0;
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <ToolBudget count={editor.toolCount} max={editor.maxTools} />
      {(filterable || known.length > AGENT_SOURCES_FILTER_MIN) && (
        <SourceFilter q={q} onQ={setQ} scope={scope} onScope={setScope} counts={totals} />
      )}
      {nothingMatches && (
        <p role="status" className="text-muted-foreground text-sm">
          {t(search ? "sourcesNoMatch" : scope === "on" ? "sourcesNoneOn" : "sourcesNoneAttention")}
        </p>
      )}
      {SOURCE_LINES.map((line) => (
        <SourceGroup
          key={`${line}|${queryKey}`}
          orgId={orgId}
          agentId={agent.id}
          line={line}
          q={search}
          scope={scope}
          pinned={pinned.filter((row) => row.line === line)}
          isOn={isOn}
          isChanged={isChanged}
          saving={editor.saving}
          onToggle={editor.toggle}
          onPage={receivePage}
        />
      ))}
      {editor.fields.map((field, index) => (
        <p key={`${field.field}-${index}`} role="alert" className="text-destructive text-sm">
          {field.field === SOURCE_IDS_FIELD && field.code === TOO_MANY_TOOLS_CODE
            ? t("toolsTooMany", { max: editor.maxTools })
            : tf(fieldMessage(field.code))}
        </p>
      ))}
    </div>
  );
}

function AppsSection({ toolSources, ...props }: Props) {
  const t = useTranslations("agents");
  const common = useTranslations("common");
  const router = useRouter();
  return (
    <SettingsSection title={t("sourcesTitle")} hint={t("sourcesHint")}>
      {toolSources.ok ? (
        <SourcePicker {...props} initial={toolSources.data} />
      ) : (
        <div className="flex flex-col items-start gap-3">
          <InlineAlert title={t("sourcesLoadFailed")}>
            {toolSources.requestId && (
              <p className="tabular text-muted-foreground text-xs break-all">
                {common("requestIdLabel")}: {toolSources.requestId}
              </p>
            )}
          </InlineAlert>
          <Button variant="outline" onClick={() => router.refresh()}>
            {common("retry")}
          </Button>
        </div>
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
            <ul className="border-divider divide-divider divide-y border-t">
              {KB_TOOL_NAMES.map((name) => (
                <li key={name} className="flex min-h-11 items-center justify-between gap-4 py-2 text-sm">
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
