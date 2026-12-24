"use client";

import { Check, ExternalLink, FileText } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";

import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { ErrorCode } from "@/lib/errors/codes.gen";
import type { KbOutlineOutput, KbReadSectionOutput, KbSearchInput, KbSearchOutput } from "@/lib/ragx/types";

import { KB_TOOLS } from "../contract";
import type { ReasoningStation, ToolStation } from "../run-view";
import { toolErrorText } from "../stream-error";
import { ToolWidget } from "../widgets/ToolWidget";
import { parseWidget, safeWidgetUrl, WIDGET_LINK_REL } from "../widgets/schema";

const FILE_TAIL = 18;

/** Long file names keep their distinguishing tail: "…hoan-tien-2026.pdf". */
function tail(fileName: string) {
  return fileName.length > FILE_TAIL ? `…${fileName.slice(-FILE_TAIL)}` : fileName;
}

export function Caret() {
  return (
    <span
      aria-hidden
      className="bg-foreground animate-caret ml-0.5 inline-block h-[1.05em] w-0.5 align-[-0.1875rem]"
    />
  );
}

export function ReasoningBody({ station, clamp = false }: { station: ReasoningStation; clamp?: boolean }) {
  return (
    <p
      className={cn(
        "mt-1 max-w-prose text-sm leading-relaxed",
        station.live ? "text-foreground" : "text-muted-foreground",
        clamp && "line-clamp-2",
      )}
    >
      {station.text}
      {station.live && <Caret />}
    </p>
  );
}

function KbSearchBody({ station }: { station: ToolStation }) {
  const t = useTranslations("chat");
  const input = station.input as Partial<KbSearchInput>;
  const output = station.output as KbSearchOutput | undefined;
  const known = Array.isArray(output?.results);
  const files = output && known ? [...new Set(output.results.map((r) => r.fileName))] : [];
  return (
    <div className="mt-1 text-sm">
      {input.query && (
        <span className="bg-kb-tint text-foreground text-caption inline-block rounded-sm px-2 py-1">
          “{input.query}”
        </span>
      )}
      {output &&
        known &&
        (output.insufficientEvidence || output.results.length === 0 ? (
          <p className="text-muted-foreground text-caption mt-2">{t("noEvidence")}</p>
        ) : (
          <div className="text-muted-foreground text-caption mt-2 flex flex-wrap items-center gap-2">
            {t("chunks", { chunks: output.results.length, docs: files.length })}
            {files.map((file) => (
              <span
                key={file}
                title={file}
                className="border-border bg-card inline-flex items-center gap-1 rounded-sm border px-2 py-1 text-xs"
              >
                <FileText aria-hidden className="size-3" />
                {tail(file)}
              </span>
            ))}
          </div>
        ))}
    </div>
  );
}

const SUMMARY_FIELDS = 2;
const LINK_FIELD = "url";
const COMPOSIO_SOURCE = "composio";

/** What the tool produced, as identifiers plus a way out to the system it touched. */
function ToolOutcome({ station }: { station: ToolStation }) {
  const t = useTranslations("chat");
  const output = (station.output ?? {}) as Record<string, unknown>;
  const ids = Object.entries(output)
    .filter(([key, value]) => key !== LINK_FIELD && (typeof value === "string" || typeof value === "number"))
    .slice(0, SUMMARY_FIELDS)
    .map(([, value]) => String(value));
  const link = typeof output[LINK_FIELD] === "string" ? safeWidgetUrl(output[LINK_FIELD]) : undefined;
  if (ids.length === 0 && !link && !station.ownerApproved) return null;
  return (
    <p className="text-muted-foreground mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      {ids.map((id) => (
        <span key={id} className="tabular text-foreground text-xs">
          {id}
        </span>
      ))}
      {station.ownerApproved && (
        <span className="inline-flex items-center gap-1">
          <Check aria-hidden className="text-success size-3.5" />
          {t("approvedNote")}
        </span>
      )}
      {link && (
        <a
          href={link}
          target="_blank"
          rel={WIDGET_LINK_REL}
          className="text-link hover:text-foreground inline-flex items-center gap-1 transition-colors"
        >
          {t("openLink", { source: station.source })}
          <ExternalLink aria-hidden className="size-3.5" />
        </a>
      )}
    </p>
  );
}

/** Reading a section, an outline or a document list shows only its label: the evidence is in the answer's roundels. */
const KB_QUIET = new Set<string>([KB_TOOLS.readSection, KB_TOOLS.outline, KB_TOOLS.listDocuments]);

export function ToolBody({ station }: { station: ToolStation }) {
  const t = useTranslations("chat");
  const locale = useLocale() as Locale;
  if (station.state === "error")
    return (
      <p className="text-destructive mt-1 text-sm">
        {station.source.toLowerCase() === COMPOSIO_SOURCE && station.errorText === ErrorCode.MCP_TOOL_FAILED
          ? t("composioToolFailed")
          : toolErrorText(station.errorText, locale, t("toolFailed"))}
      </p>
    );
  const output = station.output;
  const widget = parseWidget(output && typeof output === "object" && "ui" in output ? output.ui : undefined);
  if (widget) return <ToolWidget widget={widget} />;
  if (station.name === KB_TOOLS.search) return <KbSearchBody station={station} />;
  if (KB_QUIET.has(station.name)) return null;
  return <ToolOutcome station={station} />;
}

export function ToolLabel({ station }: { station: ToolStation }) {
  const t = useTranslations("chat");
  const b = (chunks: ReactNode) => <b className="font-semibold">{chunks}</b>;
  if (station.name === KB_TOOLS.search) return t.rich("toolKbSearch", { source: station.source, b });
  if (station.name === KB_TOOLS.readSection) {
    const output = station.output as KbReadSectionOutput | undefined;
    return output
      ? t.rich("toolKbRead", { section: output.title, file: output.fileName, b })
      : t.rich("toolKbReading", { source: station.source, b });
  }
  if (station.name === KB_TOOLS.outline) {
    const output = station.output as KbOutlineOutput | undefined;
    return t.rich("toolKbOutline", { file: output?.fileName ?? "", b });
  }
  if (station.name === KB_TOOLS.listDocuments) {
    // ragx's `data` for this tool is the document array itself (Q8).
    const output = station.output as unknown[] | undefined;
    return t.rich("toolKbList", {
      count: Array.isArray(output) ? output.length : 0,
      source: station.source,
      b,
    });
  }
  return t.rich("toolGeneric", { source: station.source, title: station.title, b });
}
