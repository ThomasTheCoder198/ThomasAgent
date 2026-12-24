"use client";

import { ArrowUp, CornerDownRight, Paperclip, Square } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import {
  useId,
  useRef,
  useState,
  type ChangeEvent,
  type ClipboardEvent,
  type FormEvent,
  type KeyboardEvent,
  type Ref,
} from "react";

import { isToolLine, lineBg } from "@/components/lines";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Textarea } from "@/components/ui/Textarea";
import { AttachmentTray } from "@/features/attachments/components/AttachmentTray";
import { ATTACHMENT_ACCEPT } from "@/features/attachments/upload-rules";
import type { AttachmentQueue } from "@/features/attachments/useAttachmentQueue";
import { useIsBelowMd } from "@/hooks/useMediaQuery";
import { useWindowDrop } from "@/hooks/useWindowDrop";
import type { Model } from "@/features/registry/types";
import { cn } from "@/lib/cn";
import { formatPercent, PERCENT } from "@/lib/format";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";
import { runeLength } from "@/lib/validation";

import { MESSAGE_MAX_RUNES, STEER_MAX_RUNES, type ChatScope } from "../contract";
import type { ToolCount } from "../useAgentToolCount";
import { ModelPicker } from "./ModelPicker";

/** What the composer needs of the attachment queue: the tray, adding and removing files, and whether Send waits. */
export type ComposerAttachments = Pick<
  AttachmentQueue,
  "items" | "event" | "add" | "remove" | "retry" | "blocking"
> & {
  readyCount: number;
};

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
  /** The chat's attachment tray (app channel only, R2); without it the composer takes no files. */
  attachments?: ComposerAttachments;
  /** A member chooses no model (D11): the Agent's default model, as a plain read-only label in the picker's place. */
  modelLabel?: string;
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

/** A member chooses no model (D11), so in the picker's place: the Agent's default model, as plain read-only text. */
function ModelLabel({ name }: { name: string | undefined }) {
  const t = useTranslations("chat");
  const isAdmin = useIsPlatformAdmin();
  if (isAdmin || !name) return null;
  const text = t("modelLabel", { name });
  return (
    <Badge variant="outline" className={cn(PILL, "text-muted-foreground max-w-48 min-w-0")} title={text}>
      <span className="truncate">{text}</span>
    </Badge>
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
  /** Ready chips in the tray: a message of files alone may go without text. */
  readyFiles: number;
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
function useDraft({ busy, canSteer, needsModel, blocked, readyFiles, restore, onSend, onSteer }: Draft) {
  const [text, setText] = useDraftText(restore);
  const length = runeLength(text.trim());
  const tooLong = length > (busy ? STEER_MAX_RUNES : MESSAGE_MAX_RUNES);
  const canSend = (length > 0 || readyFiles > 0) && !tooLong && !busy && !needsModel && !blocked;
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
  /** Why Send waits for the attachments, shown as its tooltip too. */
  sendTitle?: string;
  canSteerNow: boolean;
  onStop: () => void;
  pushRight: string;
};

/** Send while idle; while a run streams, Steer (an instruction for that run) beside Stop. */
function Actions({ busy, approvalPending, canSend, sendTitle, canSteerNow, onStop, pushRight }: ActionProps) {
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
          title={sendTitle ?? t("send")}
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

/** Ready chips let a files-only message go; any chip changes the placeholder. */
const trayFacts = (attachments: ComposerAttachments | undefined) => ({
  readyFiles: attachments?.readyCount ?? 0,
  hasChips: (attachments?.items.length ?? 0) > 0,
});

/** The paperclip, its hidden picker, page drop and pasted files; all go through the queue's one `add`. */
function useAttachInput(attachments: ComposerAttachments | undefined, busy: boolean) {
  const t = useTranslations("attachments");
  const input = useRef<HTMLInputElement>(null);
  const accepting = attachments !== undefined && !busy;
  const dragging = useWindowDrop((files) => attachments?.add(files), { enabled: accepting });

  function picked(event: ChangeEvent<HTMLInputElement>) {
    attachments?.add(Array.from(event.target.files ?? []));
    // The same file can be picked again after a failure.
    event.target.value = "";
  }

  function onPaste(event: ClipboardEvent<HTMLTextAreaElement>) {
    const files = Array.from(event.clipboardData?.files ?? []);
    if (!accepting || files.length === 0) return;
    event.preventDefault();
    attachments.add(files);
  }

  const control = attachments ? (
    <>
      <input
        ref={input}
        type="file"
        multiple
        accept={ATTACHMENT_ACCEPT}
        onChange={picked}
        className="sr-only"
        tabIndex={-1}
        aria-hidden
      />
      <Button
        variant="ghost"
        size="icon"
        aria-label={t("attach")}
        title={busy ? t("dropWait") : t("attach")}
        disabled={busy}
        onClick={() => input.current?.click()}
      >
        <Paperclip aria-hidden />
      </Button>
    </>
  ) : null;
  const dropLine = dragging ? t(busy ? "dropWait" : "dropHere") : undefined;
  const tray = attachments ? (
    <AttachmentTray {...attachments} onRemove={attachments.remove} onRetry={attachments.retry} />
  ) : null;
  return { control, tray, dragging, dropLine, onPaste, ...trayFacts(attachments) };
}

/**
 * Send waits while files are on their way or failed chips remain; the reason is visible text, not a toast. While a
 * run streams the field is a steer box and Send is not offered, so there is no reason to give.
 */
function useBlockedReason(attachments: ComposerAttachments | undefined, busy: boolean) {
  const t = useTranslations("attachments.blocked");
  const blocking = attachments?.blocking;
  if (!blocking || busy) return undefined;
  return blocking.uploading > 0 ? t("uploading", { count: blocking.uploading }) : t("failed");
}

/** The lines under the field (too long, pending approval, why Send waits for files), wired to it for assistive tech. */
function useFieldHints(hints: {
  tooLong: boolean;
  approvalPending: boolean;
  filesReason: string | undefined;
}) {
  const t = useTranslations("chat");
  const limitId = useId();
  const pendingId = useId();
  const blockedId = useId();
  const lines = [
    hints.tooLong && { id: limitId, text: t("tooLong"), tone: "text-destructive" },
    hints.approvalPending && { id: pendingId, text: t("approvalPendingHint"), tone: "text-muted-foreground" },
    hints.filesReason !== undefined && {
      id: blockedId,
      text: hints.filesReason,
      tone: "text-muted-foreground line-clamp-2",
    },
  ].filter((line) => line !== false);
  const node = lines.map((line) => (
    <p key={line.id} id={line.id} className={cn("text-caption px-4 pb-2", line.tone)}>
      {line.text}
    </p>
  ));
  return { describedBy: describedBy(lines.map((line) => line.id)), node };
}

/** The field's placeholder: the drop line while a file is dragged, the files hint with chips, else the usual one. */
function usePlaceholder(busy: boolean, hasChips: boolean, dropLine: string | undefined) {
  const t = useTranslations("chat");
  const tAttach = useTranslations("attachments");
  const compact = useIsBelowMd();
  if (dropLine) return dropLine;
  return hasChips && !busy ? tAttach("placeholderFiles") : t(placeholderKey(busy, compact));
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
  attachments,
  modelLabel,
}: Props) {
  const t = useTranslations("chat");
  // Only the admin chooses models (D11); core refuses a member's `modelId`, so the picker is not rendered for them.
  const isAdmin = useIsPlatformAdmin();
  // Models exist but none is chosen (no `chat.default` for this org): sending waits for an explicit pick.
  const needsModel = hasModels && modelId === undefined;
  const attach = useAttachInput(attachments, busy);
  const filesReason = useBlockedReason(attachments, busy);
  const draft = useDraft({
    busy,
    canSteer,
    needsModel,
    blocked: blocked || filesReason !== undefined,
    readyFiles: attach.readyFiles,
    restore,
    onSend,
    onSteer,
  });
  const placeholder = usePlaceholder(busy, attach.hasChips, attach.dropLine);
  const hints = useFieldHints({ tooLong: draft.tooLong, approvalPending, filesReason });
  // The meter's own auto margin right-aligns the buttons from sm; without a meter the buttons take it over.
  const pushRight = contextRatio === 0 ? "ml-auto" : "ml-auto sm:ml-0";

  return (
    <form
      onSubmit={draft.submit}
      className={cn(
        "border-outline bg-card shadow-sticker-lg focus-within:ring-halo rounded-lg border-[1.5px] transition-shadow duration-150 focus-within:ring-[3px]",
        // While a file is dragged over the page the composer is the target: the focus halo marks it.
        attach.dragging && "ring-halo ring-[3px]",
      )}
    >
      {attach.tray}
      <Textarea
        ref={fieldRef}
        value={draft.text}
        onChange={(event) => draft.setText(event.target.value)}
        onKeyDown={draft.onKeyDown}
        onPaste={attach.onPaste}
        rows={1}
        aria-label={t("inputLabel")}
        aria-invalid={draft.tooLong}
        aria-describedby={hints.describedBy}
        placeholder={placeholder}
        className="max-h-48 min-h-12 resize-none rounded-none border-0 bg-transparent px-4 pt-4 pb-2 focus-visible:ring-0"
      />
      {hints.node}
      <ToolProblem count={toolCount} />
      <div className="flex items-center gap-2 px-3 pb-3">
        {attach.control}
        {isAdmin && (
          <ModelPicker
            hasModels={hasModels}
            models={models}
            providerNames={providerNames}
            modelId={modelId}
            onModelChange={onModelChange}
            className={cn(PILL, "border-border text-muted-foreground max-w-48 min-w-0 max-md:min-h-11")}
          />
        )}
        <ModelLabel name={modelLabel} />
        {scope && <ScopePills scope={scope} toolCount={toolCount} />}
        <ContextMeter ratio={contextRatio} />
        <Actions
          busy={busy}
          approvalPending={approvalPending}
          canSend={draft.canSend}
          sendTitle={filesReason}
          canSteerNow={draft.canSteerNow}
          onStop={onStop}
          pushRight={pushRight}
        />
      </div>
    </form>
  );
}
