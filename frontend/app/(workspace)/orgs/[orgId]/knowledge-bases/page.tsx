import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";

import { NewKnowledgeBaseButton } from "@/features/knowledge-bases/components/KnowledgeBaseDialogs";
import { KnowledgeBaseList } from "@/features/knowledge-bases/components/KnowledgeBaseList";
import { KbTabs } from "@/features/knowledge-bases/components/KbTabs";
import { LoadFailure, ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { listKnowledgeBasesFirstPage } from "@/features/knowledge-bases/server";
import { KB_TAB_PARAM, parseKbTab } from "@/features/knowledge-bases/tabs";
import { PageHeader } from "@/features/shell/PageHeader";
import { canAccess } from "@/lib/permissions/access";
import { requireCan } from "@/lib/permissions/server";

type FirstPage = Awaited<ReturnType<typeof listKnowledgeBasesFirstPage>>;

function renderList(orgId: string, loaded: FirstPage) {
  return loaded.ok ? (
    <KnowledgeBaseList orgId={orgId} items={loaded.data.items} next={loaded.data.next} />
  ) : (
    <LoadFailure message={loaded.message} requestId={loaded.requestId} />
  );
}

/** A KB list that is not there is the 404 state; ragx being down is the retryable service state. */
function routeProblem(loaded: FirstPage | null) {
  if (!loaded || loaded.ok) return null;
  if (loaded.notFound) notFound();
  return loaded.serviceDown ? <ServiceUnavailable requestId={loaded.requestId} /> : null;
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
  const access = await requireCan(orgId, "knowledge_bases.read");
  const t = await getTranslations("kb");
  // The Connectors tab reads its own data in the browser; only the list needs the server's first page.
  const loaded = tab === "list" ? await listKnowledgeBasesFirstPage(orgId) : null;
  const unavailable = routeProblem(loaded);
  if (unavailable) return unavailable;
  const list = loaded ? renderList(orgId, loaded) : null;
  const canCreate = tab === "list" && canAccess(access, "knowledge_bases.create");
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader
        title={t("title")}
        body={t("body")}
        actions={canCreate ? <NewKnowledgeBaseButton orgId={orgId} /> : undefined}
      />
      <KbTabs orgId={orgId} tab={tab} list={list} />
    </div>
  );
}
