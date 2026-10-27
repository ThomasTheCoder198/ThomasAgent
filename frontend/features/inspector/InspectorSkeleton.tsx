import { Skeleton } from "@/components/ui/Skeleton";

const ROWS = 5;

/** Shaped like the waterfall: the summary block, then a label line and a thin bar per step. */
export function InspectorSkeleton({ message }: { message?: string }) {
  return (
    <div role="status" aria-busy className="flex flex-col gap-4 p-4">
      {message && <p className="text-muted-foreground text-sm">{message}</p>}
      <div className="flex flex-col gap-3">
        <Skeleton className="h-6 w-28" />
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-4 w-3/4" />
      </div>
      {Array.from({ length: ROWS }, (_, index) => (
        <div key={index} className="flex flex-col gap-2">
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-2 w-2/3" />
        </div>
      ))}
    </div>
  );
}
