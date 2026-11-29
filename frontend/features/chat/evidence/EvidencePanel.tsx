"use client";

import { LibraryBig, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import type { ElementType } from "react";

import { Button } from "@/components/ui/Button";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/Sheet";
import { Skeleton } from "@/components/ui/Skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { useIsBelowMd, useMediaQuery } from "@/hooks/useMediaQuery";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { describeError } from "@/lib/notify";

import { AttachmentPreviewMeta } from "@/features/attachments/components/AttachmentPreviewMeta";
import { targetName, type PreviewTarget } from "@/features/attachments/preview";
import { SourceBadge } from "../components/SourceBadge";
import type { RunUsage } from "../contract";
import type { Citation, Station } from "../run-view";
import { AttachmentDocument } from "./AttachmentDocument";
import { PreviewView } from "./PreviewView";
import { RunInspector } from "./RunInspector";
import { AttachmentEvidence, useAttachmentPlace, type AttachmentStatusOf } from "./AttachmentEvidence";
import { SourceList } from "./SourceList";
import { useFilePreview } from "./useFilePreview";

export type EvidenceTab = "evidence" | "sources" | "inspector";

/** Where Tailwind's `xl` starts (16px root font): from here the panel is a column, below it a sheet. */
const XL_MIN_WIDTH_PX = 1280;
const DOCKED_QUERY = `(min-width: ${XL_MIN_WIDTH_PX}px)`;

type Props = {
  orgId: string;
  /** The conversation: an attachment's routes live under it. */
  conversationId: string;
  /** An attachment opened from its chip; it takes the Evidence tab in place of a citation. */
  target?: PreviewTarget | undefined;
  open: boolean;
  tab: EvidenceTab;
  onTab: (tab: EvidenceTab) => void;
  onClose: () => void;
  citations: Citation[];
  /** Citation numbers the answer points at, in order of first appearance. */
  cited: readonly number[];
  selected: number | undefined;
  /** Block k of the selected source (R10); every block of it when absent. */
  selectedBlock?: number | undefined;
  onSelect: (n: number) => void;
  stations: Station[];
  usage: RunUsage | undefined;
  runId: string | undefined;
  /** The panel's run is the one streaming right now (not a settled one the owner picked). */
  live: boolean;
  /** The conversation's attachments: an attachment citation whose file has expired says so above its passage. */
  attachmentStatus?: AttachmentStatusOf;
};

/** Under the heading: an attachment's page (mono), or the KB name plate with page and section. */
function PanelMeta({ locator }: { locator: NonNullable<Citation["locator"]> }) {
  const t = useTranslations("evidence");
  const place = useAttachmentPlace();
  if (locator.attachmentId)
    return <p className="tabular text-muted-foreground mt-1 truncate text-xs">{place(locator)}</p>;
  return (
    <p className="text-muted-foreground mt-1 flex min-w-0 items-center gap-2 text-xs">
      <SourceBadge line="kb" icon={LibraryBig}>
        {locator.kbName}
      </SourceBadge>
      <span className="tabular truncate">
        {locator.pageStart ? t("pageShort", { page: locator.pageStart }) : null}
        {locator.section.length > 0 && ` · ${locator.section.join(" › ")}`}
      </span>
    </p>
  );
}

/** The file is the panel's heading; an attachment carries an overline, a KB file its name plate in the meta row. */
function PanelHeader({
  citation,
  target,
  onClose,
  Heading,
}: {
  citation: Citation | undefined;
  target: PreviewTarget | undefined;
  onClose: () => void;
  Heading: ElementType;
}) {
  const t = useTranslations("evidence");
  const tAttach = useTranslations("attachments.evidence");
  const locator = citation?.locator;
  return (
    <header className="border-divider border-b px-4 py-3">
      {(target || locator?.attachmentId) && (
        <p className="text-muted-foreground text-xs font-medium tracking-wide uppercase">
          {tAttach("overline")}
        </p>
      )}
      <div className="flex items-center gap-2">
        <Heading className="min-w-0 flex-1 truncate text-base font-semibold">
          {target ? targetName(target) : (citation?.fileName ?? t("region"))}
        </Heading>
        <Button variant="ghost" size="icon-sm" aria-label={t("close")} title={t("close")} onClick={onClose}>
          <X aria-hidden />
        </Button>
      </div>
      {target ? <AttachmentPreviewMeta target={target} /> : locator && <PanelMeta locator={locator} />}
    </header>
  );
}

function EvidenceBody({
  orgId,
  conversationId,
  target,
  citation,
  citations,
  cited,
  selected,
  selectedBlock,
  onSelect,
  attachmentStatus,
}: { orgId: string; citation: Citation | undefined } & Pick<
  Props,
  | "conversationId"
  | "target"
  | "citations"
  | "cited"
  | "selected"
  | "selectedBlock"
  | "onSelect"
  | "attachmentStatus"
>) {
  const t = useTranslations("evidence");
  if (target)
    return (
      <div className="p-3 @lg:p-4">
        <AttachmentDocument
          key={target.source === "sent" ? target.id : `${target.file.name}:${target.file.lastModified}`}
          orgId={orgId}
          target={target}
        />
      </div>
    );
  const locator = citation?.locator;
  if (!citation || !locator) return <p className="text-muted-foreground p-4 text-sm">{t("pickCitation")}</p>;
  if (locator.attachmentId)
    return (
      <AttachmentEvidence
        orgId={orgId}
        conversationId={conversationId}
        citation={citation}
        selectedBlock={selectedBlock}
        expired={attachmentStatus?.(locator.attachmentId) === "expired"}
      />
    );
  // Only the passages the answer cited are marked on the page; with none cited the retrieved ones are.
  const shown = cited.length > 0 ? cited.flatMap((n) => citations.find((c) => c.n === n) ?? []) : citations;
  const ofFile = shown.filter((c) => c.locator?.fileId === locator.fileId);
  return (
    <LoadedPreview
      key={`${locator.fileId}@${locator.fileVersion ?? ""}`}
      orgId={orgId}
      kbId={locator.kbId}
      fileId={locator.fileId}
      fileVersion={locator.fileVersion}
      citations={ofFile}
      selected={selected}
      selectedBlock={selectedBlock}
      onSelect={onSelect}
    />
  );
}

function LoadedPreview({
  orgId,
  kbId,
  fileId,
  fileVersion,
  ...rest
}: { orgId: string; kbId: string; fileId: string; fileVersion: number | undefined } & Pick<
  Props,
  "citations" | "selected" | "selectedBlock" | "onSelect"
>) {
  const t = useTranslations("evidence");
  const locale = useLocale() as Locale;
  const state = useFilePreview(orgId, kbId, fileId, fileVersion);
  if (state.status === "loading") return <Skeleton aria-busy className="bg-page/60 m-3 h-80 @lg:m-4" />;
  if (state.status === "error")
    return (
      <p className="text-destructive p-4 text-sm" role="alert">
        {describeError(state.error, locale).title || t("loadFailed")}
      </p>
    );
  return (
    <div className="p-3 @lg:p-4">
      <PreviewView preview={state.preview} {...rest} />
    </div>
  );
}

function EvidenceTabList({ sourceCount }: { sourceCount: number }) {
  const t = useTranslations("evidence");
  return (
    <TabsList aria-label={t("region")} className="px-3">
      <TabsTrigger value="evidence">{t("tabEvidence")}</TabsTrigger>
      <TabsTrigger value="sources">
        {t("tabSources")} <span className="tabular text-xs">{sourceCount}</span>
      </TabsTrigger>
      <TabsTrigger value="inspector">{t("tabInspector")}</TabsTrigger>
    </TabsList>
  );
}

const isEvidenceTab = (value: string): value is EvidenceTab =>
  value === "evidence" || value === "sources" || value === "inspector";

function PanelTabs({
  orgId,
  conversationId,
  target,
  tab,
  onTab,
  citations,
  cited,
  selected,
  selectedBlock,
  onSelect,
  stations,
  usage,
  runId,
  live,
  open,
  attachmentStatus,
}: Props) {
  const citation = citations.find((c) => c.n === selected);
  return (
    <Tabs
      value={tab}
      onValueChange={(next) => isEvidenceTab(next) && onTab(next)}
      className="min-h-0 flex-1 gap-0"
    >
      <EvidenceTabList sourceCount={cited.length || citations.length} />
      {/* The cited document stays light paper in both themes: it stands for the source file, not the UI. */}
      <TabsContent value="evidence" className="bg-pageview @container min-h-0 flex-1 overflow-y-auto">
        <EvidenceBody
          orgId={orgId}
          conversationId={conversationId}
          target={target}
          citation={citation}
          citations={citations}
          cited={cited}
          selected={selected}
          selectedBlock={selectedBlock}
          onSelect={onSelect}
          attachmentStatus={attachmentStatus}
        />
      </TabsContent>
      <TabsContent value="sources" className="min-h-0 flex-1 overflow-y-auto">
        <SourceList citations={citations} cited={cited} selected={selected} onSelect={onSelect} />
      </TabsContent>
      <TabsContent value="inspector" className="min-h-0 flex-1 overflow-y-auto">
        <RunInspector
          orgId={orgId}
          active={open && tab === "inspector"}
          live={live}
          stations={stations}
          usage={usage}
          runId={runId}
        />
      </TabsContent>
      {tab === "evidence" && !target && citations.length > 0 && (
        <div className="border-divider hidden max-h-48 overflow-y-auto border-t md:block">
          <SourceList citations={citations} cited={cited} selected={selected} onSelect={onSelect} compact />
        </div>
      )}
    </Tabs>
  );
}

/**
 * Where the evidence lives follows the room: a docked column from xl, a right sheet from md, a bottom sheet
 * (85dvh) on phones (spec §10.1). Sheets are modal, so they bring focus handling and Escape; the docked
 * column is part of the page and closes with its button.
 */
export function EvidencePanel(props: Props) {
  const { open, onClose, citations, selected, target } = props;
  const t = useTranslations("evidence");
  const docked = useMediaQuery(DOCKED_QUERY);
  const phone = useIsBelowMd();
  const citation = citations.find((c) => c.n === selected);

  if (docked) {
    if (!open) return null;
    return (
      <aside
        aria-label={t("region")}
        className="bg-card border-border animate-in slide-in-from-right-8 flex min-h-0 w-(--layer-panel-width) shrink-0 flex-col border-l duration-300"
      >
        <PanelHeader citation={citation} target={target} onClose={onClose} Heading="h2" />
        <PanelTabs {...props} />
      </aside>
    );
  }
  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent
        side={phone ? "bottom" : "right"}
        showCloseButton={false}
        aria-describedby={undefined}
        className={cn(
          "min-h-0 gap-0 p-0",
          phone ? "h-(--layer-height)" : "w-(--layer-panel-width) max-w-(--layer-width)",
        )}
      >
        <SheetTitle className="sr-only">{t("region")}</SheetTitle>
        <SheetDescription className="sr-only">{t("pickCitation")}</SheetDescription>
        {phone && <span aria-hidden className="bg-input mx-auto mt-2 h-1 w-10 shrink-0 rounded-full" />}
        <PanelHeader citation={citation} target={target} onClose={onClose} Heading="h2" />
        <PanelTabs {...props} />
      </SheetContent>
    </Sheet>
  );
}
