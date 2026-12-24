"use client";

import { Copy } from "lucide-react";
import { useTranslations } from "next-intl";
import type { RefObject } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { McpKeyCreated } from "@/lib/core/types";
import { useCopyWithToast } from "@/hooks/useCopyWithToast";

import { claudeCommand } from "../draft";

type Props = {
  created: McpKeyCreated;
  slug: string;
  onDone: () => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
};

const block =
  "bg-card border-border tabular text-caption overflow-x-auto rounded-md border p-3 leading-relaxed break-all whitespace-pre-wrap";

/**
 * The secret, shown once. Escape, an outside click and a close button are all absent: the dialog closes only through
 * "I saved the key", so a stray click cannot lose a key nobody can read again.
 */
export function KeyRevealDialog({ created, slug, onDone, returnFocusRef }: Props) {
  const t = useTranslations("mcpServer.reveal");
  const tServer = useTranslations("mcpServer");
  const copy = useCopyWithToast(tServer("copyFailed"));
  const command = claudeCommand(slug, created.endpointUrl, created.secret);
  return (
    // A controlled `open` with a no-op handler: Radix asks to close on Escape or an outside press, and nothing happens.
    <Dialog open onOpenChange={() => undefined}>
      <DialogContent
        showCloseButton={false}
        returnFocusRef={returnFocusRef}
        className="max-h-(--layer-height) overflow-y-auto"
      >
        <DialogHeading title={t("title")} description={created.key.name} />
        <InlineAlert title={t("warning")} />
        <div className="flex flex-col gap-1.5">
          <span className="text-sm font-medium">{t("keyLabel")}</span>
          <pre className={block}>
            <code>{created.secret}</code>
          </pre>
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="text-sm font-medium">{t("commandLabel")}</span>
          <pre className={block}>
            <code>{command}</code>
          </pre>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => void copy(created.secret, t("keyCopied"))}>
            <Copy aria-hidden />
            {t("copyKey")}
          </Button>
          <Button variant="outline" onClick={() => void copy(command, t("commandCopied"))}>
            <Copy aria-hidden />
            {t("copyCommand")}
          </Button>
          <Button onClick={onDone}>{t("saved")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
