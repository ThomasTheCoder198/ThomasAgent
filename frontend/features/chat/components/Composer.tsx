"use client";

import { ArrowUp, CornerDownRight, Paperclip, Square } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useId, useState, type FormEvent, type KeyboardEvent, type Ref } from "react";

import { isToolLine, lineBg } from "@/components/lines";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { useIsBelowMd } from "@/hooks/useMediaQuery";
import { Textarea } from "@/components/ui/Textarea";
import type { Model } from "@/features/registry/types";
import { cn } from "@/lib/cn";
import { formatPercent, PERCENT } from "@/lib/format";

import { MESSAGE_MAX_RUNES, STEER_MAX_RUNES, type ChatScope } from "../contract";
import type { ToolCount } from "../useAgentToolCount";
import { ModelPicker } from "./ModelPicker";

type Props = {
  busy: boolean;
  onSend: (text: string) => void;
  onStop: () => void;
  /** R17: an instruction for the run that is streaming right now. */
  onSteer: (text: string) => void;
  /** False until the run id has streamed; there is nothing to address before it. */
  canSteer: boolean;
  /** Models the server already resolved (the default one); the picker pages the rest. */
  models: Model[];
  /** Provider id -> name, to tell same-named models apart. */
  providerNames: Readonly<Record<string, string>>;
  /** Whether the org has any chat model; false hides the picker and lets a send go without a choice. */
  hasModels: boolean;
  modelId: string | undefined;
  onModelChange: (id: string) => void;
  scope: ChatScope | null;
  toolCount?: ToolCount;
  contextRatio: number;
  /** A tool is waiting for the owner's answer: the field stays open, and says what a new message does to it. */
  approvalPending?: boolean;
  /** Sending waits (the daily budget refused the last send); the field stays editable. */
  blocked?: boolean;
  /** Text to put back in the field when `key` changes: the draft a refused send took with it. */
  restore?: { key: unknown; text: string };
  /** The text field, for the caller that needs to return focus to it. */
  fieldRef?: Ref<HTMLTextAreaElement>;
};

/** The composer's pills share one 32px height; the Select trigger and the badges must line up. */
const PILL = "h-8 px-3 text-caption font-normal";

function ToolProblem({ count }: { count: ToolCount }) {
  const t = useTranslations("chat");
  if (typeof count !== "object") return null;
  return (
    <p role="status" className="text-destructive text-caption px-4 pb-2 break-words">
      {t("toolScopeUnavailable")}: {count.title}
      {count.requestId && <span className="tabular block">{count.requestId}</span>}
    </p>
  );
}

function ScopePills({ scope, toolCount }: { scope: ChatScope; toolCount: ToolCount }) {
  const t = useTranslations("chat");
  const kbName = scope.kb.missing ? t("kbDeletedShort") : scope.kb.name || t("kbNameUnavailable");
  const kbTitle = scope.kb.missing ? t("kbDeletedShort") : scope.kb.name || t("kbNameUnavailableTitle");
  return (
    <>
      <Badge
        variant="outline"
        className={cn(PILL, "hidden max-w-44 sm:inline-flex", scope.kb.missing && "text-destructive")}
        title={kbTitle}
      >
        <span
          className={cn("size-2 shrink-0 rounded-full", scope.kb.missing ? "bg-error-solid" : "bg-kb")}
          aria-hidden
        />
        <span className="truncate">{kbName}</span>
      </Badge>
      {typeof toolCount === "number" && (
        <Badge
          variant="outline"
          className={cn(PILL, "hidden md:inline-flex")}
          title={scope.toolSources.map((s) => s.name).join(", ")}
        >
          <span className="flex items-center gap-1" aria-hidden>
            {scope.toolSources.map((source) => (
              <span
                key={`${source.line}-${source.name}`}
                className={cn("size-2 rounded-full", lineBg[isToolLine(source.line) ? source.line : "model"])}
              />
            ))}
          </span>
          {t("toolScope", { count: toolCount })}
        </Badge>
      )}
    </>
  );
}

function ContextMeter({ ratio }: { ratio: number }) {
  const t = useTranslations("chat");
  const locale = useLocale();
  const percent = formatPercent(ratio, locale);
  // Nothing measured yet (no finished run, or no known window): a 0% meter would claim an empty context.
  if (ratio === 0) return null;
  return (
    <div
      role="meter"
      aria-valuemin={0}
      aria-valuemax={1}
      aria-valuenow={ratio}
      aria-label={t("contextMeter", { percent })}
      title={t("contextMeter", { percent })}
      className="tabular text-muted-foreground ml-auto hidden items-center gap-2 text-xs sm:flex"
    >
      <span className="bg-border h-1 w-16 overflow-hidden rounded-full">
        <span
          className="bg-foreground block h-full rounded-full"
          style={{ width: `${Math.min(ratio, 1) * PERCENT}%` }}
        />
      </span>
      {percent}%
    </div>
  );
}

type Draft = Pick<Props, "busy" | "canSteer" | "onSend" | "onSteer" | "restore"> & {
  needsModel: boolean;
  blocked: boolean;
};

/** The field's text. A refused send cleared it when it left; the text comes back once per refusal, never over new typing. */
function useDraftText(restore: Props["restore"]) {
  const [text, setText] = useState("");
  const [restoredFor, setRestoredFor] = useState<unknown>(undefined);
  if (restore && restore.key !== restoredFor) {
    setRestoredFor(restore.key);
    if (restore.text) setText(restore.text);
  }
  return [text, setText] as const;
}

/** The text field's state and the send/steer rules: which action Enter takes, and the caps core enforces. */
function useDraft({ busy, canSteer, needsModel, blocked, restore, onSend, onSteer }: Draft) {
  const [text, setText] = useDraftText(restore);
  const length = [...text.trim()].length;
  const tooLong = length > (busy ? STEER_MAX_RUNES : MESSAGE_MAX_RUNES);
  const canSend = length > 0 && !tooLong && !busy && !needsModel && !blocked;
  const canSteerNow = length > 0 && !tooLong && busy && canSteer;

  function submit(event?: FormEvent) {
    event?.preventDefault();
    if (canSend) onSend(text.trim());
    else if (canSteerNow) onSteer(text.trim());
    else return;
    setText("");
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    // Vietnamese IMEs (Telex, VNI) commit with Enter; never send half-composed text.
    if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) submit(event);
  }

  return { text, setText, tooLong, canSend, canSteerNow, submit, onKeyDown };
}

type ActionProps = {
  busy: boolean;
  approvalPending: boolean;
  canSend: boolean;
  canSteerNow: boolean;
  onStop: () => void;
  pushRight: string;
};

/** Send while idle; while a run streams, Steer (an instruction for that run) beside Stop. */
function Actions({ busy, approvalPending, canSend, canSteerNow, onStop, pushRight }: ActionProps) {
  const t = useTranslations("chat");
  if (!busy) {
    return (
      <div className={cn("flex items-center gap-2", pushRight)}>
        {approvalPending && (
          <Button
            type="button"
            size="icon"
            aria-label={t("stop")}
            title={t("stop")}
            onClick={onStop}
            className="rounded-full"
          >
            <Square aria-hidden className="size-3.5 fill-current" />
          </Button>
        )}
        <Button
          type="submit"
          size="icon"
          aria-label={t("send")}
          title={t("send")}
          disabled={!canSend}
          className="rounded-full"
        >
          <ArrowUp aria-hidden />
        </Button>
      </div>
    );
  }
  return (
    <div className={cn("flex items-center gap-2", pushRight)}>
      <Button
        type="submit"
        variant="secondary"
        size="icon"
        aria-label={t("steer")}
        title={t("steer")}
        disabled={!canSteerNow}
        className="rounded-full"
      >
        <CornerDownRight aria-hidden />
      </Button>
      <Button
        type="button"
        size="icon"
        aria-label={t("stop")}
        title={t("stop")}
        onClick={onStop}
        className="rounded-full"
      >
        <Square aria-hidden className="size-3.5 fill-current" />
      </Button>
    </div>
  );
}

/** `aria-describedby` from the ids that apply; undefined when none does. */
const describedBy = (ids: Array<string | false>) => ids.filter(Boolean).join(" ") || undefined;

/** While a run streams the field is a steer box; on a phone the tool hint is dropped, as a wrapped line strands a word. */
function placeholderKey(busy: boolean, compact: boolean) {
  if (busy) return "steerPlaceholder";
  return compact ? "placeholderShort" : "placeholder";
}

/** The one surface with a sticker: a card with an ink outline that blooms a soft halo (no ring offset) on focus. */
export function Composer({
  busy,
  onSend,
  onStop,
  onSteer,
  canSteer,
  models,
  providerNames,
  hasModels,
  modelId,
  onModelChange,
  scope,
  toolCount,
  contextRatio,
  blocked = false,
  approvalPending = false,
  restore,
  fieldRef,
}: Props) {
  const t = useTranslations("chat");
  const compact = useIsBelowMd();
  // Models exist but none is chosen (no `chat.default` for this org): sending waits for an explicit pick.
  const needsModel = hasModels && modelId === undefined;
  const limitId = useId();
  const pendingId = useId();
  const draft = useDraft({ busy, canSteer, needsModel, blocked, restore, onSend, onSteer });
  // The meter's own auto margin right-aligns the buttons from sm; without a meter the buttons take it over.
  const pushRight = contextRatio === 0 ? "ml-auto" : "ml-auto sm:ml-0";

  return (
    <form
      onSubmit={draft.submit}
      className="border-outline bg-card shadow-sticker-lg focus-within:ring-halo rounded-lg border-[1.5px] transition-shadow duration-150 focus-within:ring-[3px]"
    >
      <Textarea
        ref={fieldRef}
        value={draft.text}
        onChange={(event) => draft.setText(event.target.value)}
        onKeyDown={draft.onKeyDown}
        rows={1}
        aria-label={t("inputLabel")}
        aria-invalid={draft.tooLong}
        aria-describedby={describedBy([draft.tooLong && limitId, approvalPending && pendingId])}
        placeholder={t(placeholderKey(busy, compact))}
        className="max-h-48 min-h-12 resize-none rounded-none border-0 bg-transparent px-4 pt-4 pb-2 focus-visible:ring-0"
      />
      {draft.tooLong && (
        <p id={limitId} className="text-destructive text-caption px-4 pb-2">
          {t("tooLong")}
        </p>
      )}
      {approvalPending && (
        <p id={pendingId} className="text-muted-foreground text-caption px-4 pb-2">
          {t("approvalPendingHint")}
        </p>
      )}
      <ToolProblem count={toolCount} />
      <div className="flex items-center gap-2 px-3 pb-3">
        <Button variant="ghost" size="icon" aria-label={t("attachSoon")} title={t("attachSoon")} disabled>
          <Paperclip aria-hidden />
        </Button>
        <ModelPicker
          hasModels={hasModels}
          models={models}
          providerNames={providerNames}
          modelId={modelId}
          onModelChange={onModelChange}
          className={cn(PILL, "border-border text-muted-foreground max-w-48 min-w-0 max-md:min-h-11")}
        />
        {scope && <ScopePills scope={scope} toolCount={toolCount} />}
        <ContextMeter ratio={contextRatio} />
        <Actions
          busy={busy}
          approvalPending={approvalPending}
          canSend={draft.canSend}
          canSteerNow={draft.canSteerNow}
          onStop={onStop}
          pushRight={pushRight}
        />
      </div>
    </form>
  );
}
