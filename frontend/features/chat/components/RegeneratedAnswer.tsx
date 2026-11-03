"use client";

import { ChevronDown } from "lucide-react";
import { useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/ui/Button";
import { cn } from "@/lib/cn";

import { Answer } from "./Answer";

type Props = {
  text: string;
  citationNumbers: readonly number[];
  selected?: number;
  onCite: (n: number, block?: number) => void;
};

/**
 * M6 measure 4: when the citation check flagged claims, core writes the answer once more. The flagged answer stays
 * above, whole; this folded block holds the second version so the reader can compare instead of losing the first.
 */
export function RegeneratedAnswer({ text, citationNumbers, selected, onCite }: Props) {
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
        className="text-muted-foreground hover:text-foreground max-w-full rounded-full text-[0.8125rem] font-medium"
      >
        <span className="truncate">{t("regeneratedTitle")}</span>
        <ChevronDown aria-hidden className={cn("transition-transform", expanded && "rotate-180")} />
      </Button>
      {expanded && (
        <div id={bodyId} className="border-border mt-3 border-l-2 pl-4">
          <p className="text-muted-foreground mb-3 text-[0.8125rem]">{t("regeneratedNote")}</p>
          <Answer
            text={text}
            streaming={false}
            citationNumbers={citationNumbers}
            flagged={new Set()}
            selected={selected}
            onCite={onCite}
          />
        </div>
      )}
    </div>
  );
}
