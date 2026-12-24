import { LoadingStatus } from "@/components/LoadingStatus";
import { JobsSkeleton } from "@/features/jobs/JobsSkeleton";

export default function JobsLoading() {
  return (
    <LoadingStatus>
      <JobsSkeleton />
    </LoadingStatus>
  );
}
