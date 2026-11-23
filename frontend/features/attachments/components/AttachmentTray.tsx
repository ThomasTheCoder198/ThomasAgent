"use client";

import { X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import type { KeyboardEvent, ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";
import { formatPercent } from "@/lib/format";

import { ATTACHMENT_MAX_PER_MESSAGE } from "../upload-rules";
import type { AttachmentEvent, AttachmentItem } from "../useAttachmentQueue";
import {
  AttachmentChip,
  ChipBody,
  ChipProgress,
  useAttachmentFailureText,
  useReadyText,
} from "./AttachmentChip";

/** From this many chips the tray shows how close the message is to its cap. */
export const TRAY_COUNTER_FROM = 15;

type Props = {
  items: readonly AttachmentItem[];
  event: AttachmentEvent | undefined;
  onRemove: (key: string) => void;
  onRetry: (key: string) => void;
};

const REMOVE_KEYS: ReadonlySet<string> = new Set(["Delete", "Backspace"]);

const uploadRatio = (item: AttachmentItem) =>
  item.file.size > 0 ? Math.min(1, item.loaded / item.file.size) : 0;

/** The chip's one state, as words: waiting, the upload's percent, reading, the ready outcome, or the failure. */
function useDraftState() {
  const t = useTranslations("attachments.state");
  const locale = useLocale();
  const failureText = useAttachmentFailureText();
  const readyText = useReadyText();
  return (item: AttachmentItem): ReactNode => {
    if (item.state === "failed" && item.failure) return failureText(item.failure);
    if (item.state === "queued") return t("queued");
    if (item.state === "uploading")
      return t("uploading", { percent: formatPercent(uploadRatio(item), locale) });
    if (item.state === "processing") return t("processing");
    return readyText(item.attachment);
  };
}

function DraftChip({
  item,
  onRemove,
  onRetry,
}: { item: AttachmentItem } & Pick<Props, "onRemove" | "onRetry">) {
  const t = useTranslations("attachments");
  const stateText = useDraftState();
  const failed = item.state === "failed";

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.target !== event.currentTarget || !REMOVE_KEYS.has(event.key)) return;
    event.preventDefault();
    onRemove(item.key);
  }

  return (
    <AttachmentChip
      role="listitem"
      tone={failed ? "failed" : "default"}
      // Focusable so Delete/Backspace remove it; the remove button is the pointer and screen-reader path.
      tabIndex={0}
      aria-label={item.file.name}
      onKeyDown={onKeyDown}
      className="focus-visible:ring-halo snap-start outline-none focus-visible:ring-[3px]"
    >
      <ChipBody
        name={item.file.name}
        sizeBytes={item.file.size}
        working={item.state === "processing"}
        tone={failed ? "failed" : "default"}
        state={stateText(item)}
      />
      {failed && item.failure?.retryable && (
        <Button variant="link" size="sm" className="text-xs" onClick={() => onRetry(item.key)}>
          {t("retry")}
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon-sm"
        className="shrink-0"
        aria-label={t("remove", { name: item.file.name })}
        title={t("remove", { name: item.file.name })}
        onClick={() => onRemove(item.key)}
      >
        <X aria-hidden />
      </Button>
      {item.state === "uploading" && <ChipProgress ratio={uploadRatio(item)} />}
    </AttachmentChip>
  );
}

/** One polite line per settled chip: ready, or failed with the reason. */
function Announcer({ event, items }: Pick<Props, "event" | "items">) {
  const t = useTranslations("attachments.announce");
  const failureText = useAttachmentFailureText();
  const item = event ? items.find((i) => i.key === event.key) : undefined;
  let text = "";
  if (event?.kind === "ready") text = t("ready", { name: event.name });
  if (event?.kind === "failed" && item?.failure) {
    const reason = failureText(item.failure);
    text = t("failed", { name: event.name, reason: typeof reason === "string" ? reason : item.failure.code });
  }
  return (
    <span aria-live="polite" aria-atomic="true" className="sr-only">
      {text}
    </span>
  );
}

/**
 * The chips inside the composer, above the text field. Desktop wraps up to two rows then scrolls; phones keep one
 * horizontal row so the field never leaves the screen.
 */
export function AttachmentTray({ items, event, onRemove, onRetry }: Props) {
  const t = useTranslations("attachments");
  return (
    <>
      <Announcer event={event} items={items} />
      {items.length > 0 && (
        <div className="flex items-start gap-2 px-3 pt-3">
          <div
            role="list"
            aria-label={t("trayLabel")}
            className={cn(
              "flex min-w-0 flex-1 gap-2",
              "max-md:snap-x max-md:[scrollbar-width:none] max-md:overflow-x-auto",
              "md:max-h-[5.5rem] md:flex-wrap md:overflow-y-auto",
            )}
          >
            {items.map((item) => (
              <DraftChip key={item.key} item={item} onRemove={onRemove} onRetry={onRetry} />
            ))}
          </div>
          {items.length >= TRAY_COUNTER_FROM && (
            <span className="tabular text-muted-foreground shrink-0 self-center text-xs">
              {t("counter", { count: items.length, max: ATTACHMENT_MAX_PER_MESSAGE })}
            </span>
          )}
        </div>
      )}
    </>
  );
}
