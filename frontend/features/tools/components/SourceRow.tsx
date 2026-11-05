import Link from "next/link";
import type { ReactNode } from "react";

import { lineBg, type ToolLine } from "@/components/lines";
import { cn } from "@/lib/cn";

type Props = {
  href: string;
  line: ToolLine;
  name: string;
  /** Mono sub-line: slug, version, transport. */
  meta: string;
  /** Right side: tool count, status. Wraps under the name on phones. */
  children: ReactNode;
};

/**
 * One ruled row of a source index (App, MCP server). The stem at the left carries the source colour from
 * `lines.ts`; the name and meta line truncate (full text in `title`) so long names never push the row wide.
 */
export function SourceRow({ href, line, name, meta, children }: Props) {
  return (
    <li>
      <Link
        href={href}
        aria-label={name}
        className="hover:bg-accent focus-visible:ring-ring grid min-h-11 min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-2 py-3 focus-visible:ring-2 md:grid-cols-[auto_minmax(0,1fr)_auto]"
      >
        <span aria-hidden className={cn("w-1 self-stretch rounded-full", lineBg[line])} />
        <span className="min-w-0">
          <span className="block truncate font-semibold" title={name}>
            {name}
          </span>
          <span className="text-muted-foreground block truncate font-mono text-xs" title={meta}>
            {meta}
          </span>
        </span>
        <span className="col-start-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm md:col-start-3">
          {children}
        </span>
      </Link>
    </li>
  );
}
