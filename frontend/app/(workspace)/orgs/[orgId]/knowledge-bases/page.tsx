import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";

import { NewKnowledgeBaseButton } from "@/features/knowledge-bases/components/KnowledgeBaseDialogs";
import { KnowledgeBaseList } from "@/features/knowledge-bases/components/KnowledgeBaseList";
import { KbTabs } from "@/features/knowledge-bases/components/KbTabs";
import { LoadFailure, ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { listKnowledgeBasesFirstPage } from "@/features/knowledge-bases/server";
import { KB_TAB_PARAM, parseKbTab } from "@/features/knowledge-bases/tabs";
import { PageHeader } from "@/features/shell/PageHeader";

type FirstPage = Awaited<ReturnType<typeof listKnowledgeBasesFirstPage>>;

function renderList(orgId: string, loaded: FirstPage) {
  return loaded.ok ? (
    <KnowledgeBaseList orgId={orgId} items={loaded.data.items} next={loaded.data.next} />
  ) : (
    <LoadFailure message={loaded.message} requestId={loaded.requestId} />
  );
}

export default async function KnowledgeBasesPage({
  params,
  searchParams,
}: {
  params: Promise<{ orgId: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const orgId = decodeURIComponent((await params).orgId);
  const tab = parseKbTab((await searchParams)[KB_TAB_PARAM]);
  const t = await getTranslations("kb");
  // The Connectors tab reads its own data in the browser; only the list needs the server's first page.
  const loaded = tab === "list" ? await listKnowledgeBasesFirstPage(orgId) : null;
  if (loaded && !loaded.ok && loaded.notFound) notFound();
  if (loaded && !loaded.ok && loaded.serviceDown) return <ServiceUnavailable requestId={loaded.requestId} />;
  const list = loaded ? renderList(orgId, loaded) : null;
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader
        title={t("title")}
        body={t("body")}
        actions={tab === "list" ? <NewKnowledgeBaseButton orgId={orgId} /> : undefined}
      />
      <KbTabs orgId={orgId} tab={tab} list={list} />
    </div>
  );
}
