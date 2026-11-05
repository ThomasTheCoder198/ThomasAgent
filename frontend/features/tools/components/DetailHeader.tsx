import Link from "next/link";
import type { ReactNode } from "react";

import { PageHeader } from "@/features/shell/PageHeader";

export function DetailHeader({
  title,
  body,
  actions,
  back,
}: {
  title: string;
  body: string;
  actions: ReactNode;
  back: string;
}) {
  return (
    <div className="[&>header]:pt-2">
      <div className="mx-auto w-full max-w-5xl px-4 pt-6 md:px-6 md:pt-10 lg:px-8">
        <Link
          href="/tools"
          className="text-primary inline-flex min-h-11 items-center text-sm underline md:min-h-0"
        >
          {back}
        </Link>
      </div>
      <PageHeader title={title} body={body} actions={actions} />
    </div>
  );
}
