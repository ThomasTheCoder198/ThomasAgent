"use client";
import Link from "next/link";
import { useTranslations } from "next-intl";
import type { Loaded } from "@/lib/api/loaded";
import type { AppDetail as Detail, SigningKeys, ToolCall } from "@/lib/core/types";
import type { Page } from "@/lib/api/client";
import { LoadFailure } from "@/features/knowledge-bases/components/LoadFailure";
import { PageHeader } from "@/features/shell/PageHeader";
import { jwksUrl } from "../format";
import { UploadAppButton } from "./UploadAppDialog";
import { DeleteAppDialog } from "./DeleteAppDialog";
import { VersionList } from "./VersionList";
import { ToolTable } from "./ToolTable";
import { ConnectionFacts } from "./ConnectionFacts";
import { ToolCallList } from "./ToolCallList";
type Props = {
  orgId: string;
  detail: Detail;
  keys: Loaded<SigningKeys>;
  history: Loaded<{ data: ToolCall[]; page: Page }>;
  publicCoreUrl?: string;
};
export function AppDetail({ orgId, detail, keys, history, publicCoreUrl }: Props) {
  const t = useTranslations("tools"),
    { app } = detail;
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader
        title={app.name}
        body={`${app.slug} · ${detail.versions.find((version) => version.active)?.version ?? t("noActive")}`}
        actions={
          <div className="flex flex-wrap gap-3">
            <UploadAppButton orgId={orgId} />
            <DeleteAppDialog orgId={orgId} appId={app.id} name={app.name} />
          </div>
        }
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <Link href="/tools" className="text-primary mb-6 inline-flex min-h-11 items-center underline">
          {t("back")}
        </Link>
        <section className="border-border border-t py-6">
          <h2 className="text-lg font-semibold">{t("versions")}</h2>
          <VersionList orgId={orgId} appId={app.id} versions={detail.versions} />
        </section>
        <section className="border-border border-t py-6">
          <h2 className="text-lg font-semibold">{t("title")}</h2>
          <ToolTable orgId={orgId} tools={detail.tools} />
        </section>
        <section className="border-border border-t py-6">
          <h2 className="text-lg font-semibold">{t("connection")}</h2>
          {keys.ok ? (
            <ConnectionFacts
              audience={detail.audience}
              jwksUrl={jwksUrl(keys.data.jwksPath, publicCoreUrl)}
              keys={keys.data.keys}
            />
          ) : (
            <LoadFailure message={keys.message} requestId={keys.requestId} />
          )}
        </section>
        <section className="border-border border-t py-6">
          <h2 className="text-lg font-semibold">{t("calls")}</h2>
          {history.ok ? (
            <ToolCallList
              key={`${app.id}-${history.data.data.map((row) => row.id).join(",")}`}
              orgId={orgId}
              appId={app.id}
              rows={history.data.data}
              cursor={history.data.page.cursor}
            />
          ) : (
            <LoadFailure message={history.message} requestId={history.requestId} />
          )}
        </section>
      </div>
    </div>
  );
}
