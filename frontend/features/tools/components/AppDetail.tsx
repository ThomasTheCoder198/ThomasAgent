"use client";

import { useLocale, useTranslations } from "next-intl";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { LoadFailure } from "@/features/knowledge-bases/components/LoadFailure";
import type { Locale } from "@/i18n/config";
import type { Loaded } from "@/lib/api/loaded";
import type { AppDetailMetadata, SigningKeys } from "@/lib/core/types";
import { APP_DETAIL_TABS } from "../contract";
import { jwksUrl } from "../format";
import { appToolsSource } from "../pages";
import { ConnectionFacts } from "./ConnectionFacts";
import { DetailHeader } from "./DetailHeader";
import { DeleteAppDialog } from "./DeleteAppDialog";
import { ToolCallList } from "./ToolCallList";
import { ToolList } from "./ToolList";
import { UploadAppButton } from "./UploadAppDialog";
import { VersionList } from "./VersionList";

type Props = {
  orgId: string;
  detail: AppDetailMetadata;
  keys: Loaded<SigningKeys>;
  publicCoreUrl?: string;
  /** Changes on every server render; remounts the lists so they reload after an upload or an activation. */
  renderKey: string;
};

/** An App: header, then Công cụ (default) · Phiên bản · Kết nối · Lịch sử gọi, each a short paged list. */
export function AppDetail({ orgId, detail, keys, publicCoreUrl, renderKey }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    { app } = detail;
  return (
    <div className="h-full overflow-y-auto">
      <DetailHeader
        back={t("back")}
        title={app.name}
        body={`${app.slug} · ${t(app.activeVersionId ? "active" : "inactive")}`}
        actions={
          <div className="flex flex-wrap gap-3">
            <UploadAppButton orgId={orgId} />
            <DeleteAppDialog orgId={orgId} appId={app.id} name={app.name} />
          </div>
        }
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        <Tabs defaultValue={APP_DETAIL_TABS[0]}>
          <TabsList>
            {APP_DETAIL_TABS.map((tab) => (
              <TabsTrigger key={tab} value={tab}>
                {t(`tabs.${tab}`)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="tools">
            <ToolList
              key={renderKey}
              orgId={orgId}
              source={appToolsSource(orgId, app.id, locale)}
              empty={t("noTools")}
            />
          </TabsContent>
          <TabsContent value="versions">
            <VersionList key={renderKey} orgId={orgId} appId={app.id} />
          </TabsContent>
          <TabsContent value="connection">
            {keys.ok ? (
              <ConnectionFacts
                audience={detail.audience}
                jwksUrl={jwksUrl(keys.data.jwksPath, publicCoreUrl)}
                keys={keys.data.keys}
              />
            ) : (
              <LoadFailure message={keys.message} requestId={keys.requestId} />
            )}
          </TabsContent>
          <TabsContent value="calls">
            <ToolCallList key={renderKey} orgId={orgId} appId={app.id} />
          </TabsContent>
        </Tabs>
      </div>
    </div>
  );
}
