"use client";

import { Check, Copy } from "lucide-react";
import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { useCopyWithCheck } from "@/hooks/useCopyWithCheck";

const LANGUAGE_CLASS = "language-";

/** The minimal slice of a hast node that holds code: react-markdown hands `pre` its element tree, not a string. */
export type CodeNode = {
  type?: string;
  value?: string;
  tagName?: string;
  properties?: { className?: unknown };
  children?: CodeNode[];
};

function textOf(node: CodeNode): string {
  if (node.type === "text") return node.value ?? "";
  return (node.children ?? []).map(textOf).join("");
}

/**
 * The fenced block's source and language read from the `<code>` child of a Markdown `<pre>`. The text comes from
 * the tree rather than the rendered children so the Copy button never depends on how the body is drawn.
 */
export function codeOfPre(pre: CodeNode | undefined): { code: string; language?: string } {
  const code = pre?.children?.find((child) => child.tagName === "code");
  if (!code) return { code: pre ? textOf(pre) : "" };
  const classes = Array.isArray(code.properties?.className) ? (code.properties.className as unknown[]) : [];
  const tag = classes.find((c): c is string => typeof c === "string" && c.startsWith(LANGUAGE_CLASS));
  // A fence's closing newline belongs to the syntax, not to the code that gets copied.
  return { code: textOf(code).replace(/\n$/, ""), language: tag?.slice(LANGUAGE_CLASS.length) };
}

/**
 * A fenced block in an assistant answer: flat sand surface and hairline, a header with the language and Copy, and
 * a body that scrolls sideways inside itself. Code is never wrapped, so a long line cannot widen the page.
 */
export function CodeBlock({ code, language }: { code: string; language?: string }): ReactNode {
  const t = useTranslations("chat");
  const { copied, copy } = useCopyWithCheck();

  return (
    <figure
      data-slot="code-block"
      className="border-border bg-muted my-4 max-w-full min-w-0 overflow-hidden rounded-sm border"
    >
      <figcaption className="border-border text-muted-foreground flex items-center justify-between gap-2 border-b py-1 pr-1 pl-4">
        <span className="font-mono text-xs">{language ?? t("codeLabel")}</span>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={copied ? t("copied") : t("copyCode")}
          title={copied ? t("copied") : t("copyCode")}
          onClick={() => void copy(code)}
        >
          {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
        </Button>
      </figcaption>
      {/* tabIndex: a keyboard user must be able to scroll an overflowing block (WCAG 2.1.1). */}
      <pre
        tabIndex={0}
        className="text-caption text-foreground overflow-x-auto p-4 leading-relaxed whitespace-pre focus-visible:outline-offset-[-2px]"
      >
        <code className="font-mono">{code}</code>
      </pre>
    </figure>
  );
}

/** Inline `code` in prose: tinted, mono and tight, so an identifier reads as one unit inside a sentence. */
export function InlineCode({ children }: { children?: ReactNode }) {
  return (
    <code className="bg-muted text-foreground text-caption rounded-sm px-1 py-0.5 font-mono">{children}</code>
  );
}
