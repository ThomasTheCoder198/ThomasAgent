import { LoadingStatus } from "@/components/LoadingStatus";
import { AgentSettingsSkeleton } from "@/features/agents/AgentSettingsSkeleton";

export default function AgentLoading() {
  return (
    <LoadingStatus>
      <AgentSettingsSkeleton />
    </LoadingStatus>
  );
}
