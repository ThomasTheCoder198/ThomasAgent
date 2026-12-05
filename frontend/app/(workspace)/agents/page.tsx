import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { InlineAlert } from "@/components/ui/InlineAlert";
import { AgentList } from "@/features/agents/AgentList";
import { listAgentsFirstPage } from "@/features/agents/server";
import { getModelChoice, loadChatModels } from "@/features/chat/server";
import { NewAgentButton } from "@/features/agents/components/NewAgentDialog";
import { listKnowledgeBases, type KbLoad } from "@/features/knowledge-bases/server";
import { LoadFailure, ServiceUnavailable } from "@/features/knowledge-bases/components/LoadFailure";
import { NoOrgState } from "@/features/orgs/NoOrgState";
import { getCurrentOrg } from "@/features/orgs/server";
import { canAccess } from "@/lib/permissions/access";
import { requireCan } from "@/lib/permissions/server";
import { PageHeader } from "@/features/shell/PageHeader";

/** The names the list shows for each agent's model; platform data, so a member's list carries none. */
async function chatModelNames(orgId: string, isAdmin: boolean) {
  if (!isAdmin) return { names: {}, defaultModelId: undefined };
  const [choice, chatModels] = await Promise.all([getModelChoice(orgId), loadChatModels()]);
  return {
    names: Object.fromEntries(chatModels.map((m) => [m.id, m.displayName])),
    defaultModelId: choice.defaultModelId,
  };
}
const NO_KBS: KbLoad<never[]> = { ok: true, data: [] };

function kbRouteError(kbs: KbLoad<unknown>) {
  if (kbs.ok) return null;
  if (kbs.notFound) notFound();
  return kbs.serviceDown ? <ServiceUnavailable requestId={kbs.requestId} /> : null;
}

export default async function AgentsPage() {
  const { org, failed, requestId } = await getCurrentOrg();
  if (failed) return <ServiceUnavailable requestId={requestId} />; // a 5xx is not "no organization" (frontend rule 9)
  if (!org) return <NoOrgState />;
  const access = await requireCan(org.id, "agents.read");
  const canCreate = canAccess(access, "agents.create");
  // The KB list serves only the create dialog; models and the default model are platform data, and only the admin
  // chooses models, so a member's list is read without any of them.
  const [t, agents, models, kbs] = await Promise.all([
    getTranslations("agents"),
    listAgentsFirstPage(org.id),
    chatModelNames(org.id, access.isPlatformAdmin),
    canCreate ? listKnowledgeBases(org.id) : NO_KBS,
  ]);
  const kbError = kbRouteError(kbs);
  if (kbError) return kbError;
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader
        title={t("title")}
        body={t("subtitle")}
        actions={
          canCreate && kbs.ok ? <NewAgentButton orgId={org.id} knowledgeBases={kbs.data} /> : undefined
        }
      />
      <div className="mx-auto w-full max-w-5xl px-4 pb-16 md:px-6 lg:px-8">
        {!kbs.ok ? (
          <LoadFailure message={kbs.message} requestId={kbs.requestId} />
        ) : agents.ok ? (
          <AgentList orgId={org.id} agents={agents.data.agents} next={agents.data.next} models={models} />
        ) : (
          <InlineAlert title={t("loadFailed")} detail={agents.message} />
        )}
      </div>
    </div>
  );
}
