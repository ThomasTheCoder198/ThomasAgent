import { Skeleton } from "@/components/ui/Skeleton";
const SKELETON_ROWS = ["first", "second", "third"];
export function AppListSkeleton({ detail = false }: { detail?: boolean }) {
  return (
    <div aria-busy="true" className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-4 py-8 md:px-6 lg:px-8">
      <Skeleton className="h-10 w-48" />
      <Skeleton className="h-5 w-64 max-w-full" />
      {SKELETON_ROWS.map((row) => (
        <div key={row} className="border-divider flex flex-col gap-4 border-t py-6">
          <Skeleton className="h-6 w-40" />
          <Skeleton className={detail ? "h-24 w-full" : "h-8 w-full"} />
        </div>
      ))}
    </div>
  );
}
