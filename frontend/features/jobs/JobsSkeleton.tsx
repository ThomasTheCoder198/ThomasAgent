import { Skeleton } from "@/components/ui/Skeleton";

const SECTIONS = 3;
const ROWS = 2;

/** The header, then each queue's heading and a couple of entry rows, in their final positions. */
export function JobsSkeleton() {
  return (
    <div aria-hidden>
      <div className="mx-auto w-full max-w-5xl px-4 pt-6 pb-6 md:px-6 md:pt-10 md:pb-8 lg:px-8">
        <Skeleton className="h-9 w-48" />
        <Skeleton className="mt-3 h-5 w-96 max-w-full" />
      </div>
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-4 pb-12 md:px-6 lg:px-8">
        {Array.from({ length: SECTIONS }, (_, section) => (
          <div key={section} className="flex flex-col gap-3">
            <Skeleton className="h-6 w-40" />
            {Array.from({ length: ROWS }, (_, row) => (
              <Skeleton key={row} className="h-16 w-full" />
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
