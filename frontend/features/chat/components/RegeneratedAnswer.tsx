"use client";

import { ChevronDown } from "lucide-react";
import { useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";

import type { Citation } from "../run-view";
import { Answer } from "./Answer";

type Props = {
  text: string;
  citations: readonly Citation[];
  selected?: number;
  onCite: (n: number, block?: number) => void;
};

/**
 * M6 measure 4: when the citation check flagged claims, core writes the answer once more. The flagged answer stays
 * above, whole; this folded block holds the second version so the reader can compare instead of losing the first.
 */
export function RegeneratedAnswer({ text, citations, selected, onCite }: Props) {
  const t = useTranslations("chat");
  const [expanded, setExpanded] = useState(false);
  const bodyId = useId();
  return (
    <div className="mt-3">
      <Button
        variant="secondary"
        size="sm"
        onClick={() => setExpanded((v) => !v)}
        aria-expanded={expanded}
        aria-controls={bodyId}
        className="text-muted-foreground hover:text-foreground text-caption max-w-full rounded-full font-medium"
      >
        <span className="truncate">{t("regeneratedTitle")}</span>
        <ChevronDown aria-hidden className={cn("transition-transform", expanded && "rotate-180")} />
      </Button>
      {expanded && (
        <div id={bodyId} className="border-border mt-3 border-l-2 pl-4">
          <p className="text-muted-foreground text-caption mb-3">{t("regeneratedNote")}</p>
          <Answer
            text={text}
            streaming={false}
            citations={citations}
            flagged={new Set()}
            selected={selected}
            onCite={onCite}
          />
        </div>
      )}
    </div>
  );
}
