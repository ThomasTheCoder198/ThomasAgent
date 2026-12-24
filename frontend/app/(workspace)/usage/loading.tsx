import { LoadingStatus } from "@/components/LoadingStatus";
import { UsageSkeleton } from "@/features/usage/UsageSkeleton";

export default function UsageLoading() {
  return (
    <LoadingStatus>
      <UsageSkeleton />
    </LoadingStatus>
  );
}
