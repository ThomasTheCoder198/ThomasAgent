import { Skeleton } from "@/components/ui/Skeleton";

const TABLE_ROWS = 4;

/** Header, the filter row, the headline figures, the chart and a table, in their final positions. */
export function UsageSkeleton() {
  return (
    <div aria-hidden>
      <div className="mx-auto w-full max-w-5xl px-4 pt-6 pb-6 md:px-6 md:pt-10 md:pb-8 lg:px-8">
        <Skeleton className="h-9 w-48" />
        <Skeleton className="mt-3 h-5 w-96 max-w-full" />
      </div>
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-4 pb-12 md:px-6 lg:px-8">
        <div className="flex flex-wrap gap-6">
          <Skeleton className="h-10 w-64 max-md:h-11" />
          <Skeleton className="h-10 w-48 max-md:h-11" />
        </div>
        <div className="flex flex-wrap gap-8">
          <Skeleton className="h-12 w-40" />
          <Skeleton className="h-8 w-24" />
          <Skeleton className="h-8 w-32" />
        </div>
        <Skeleton className="h-52 w-full" />
        <div className="flex flex-col gap-2">
          {Array.from({ length: TABLE_ROWS }, (_, row) => (
            <Skeleton key={row} className="h-10 w-full" />
          ))}
        </div>
      </div>
    </div>
  );
}
