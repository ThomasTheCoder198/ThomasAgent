import Link from "next/link";
import { ChevronRight } from "lucide-react";

export function Breadcrumb({ items }: { items: readonly { href: string; label: string }[] }) {
  return (
    <nav aria-label="Breadcrumb" className="text-caption text-muted-foreground min-w-0">
      <ol className="flex min-w-0 flex-wrap items-center gap-x-2">
        {items.map((item, index) => (
          <li key={item.href} className="flex min-w-0 items-center gap-2">
            {index > 0 && <ChevronRight aria-hidden className="size-3 shrink-0" />}
            <Link
              href={item.href}
              title={item.label}
              className="focus-visible:ring-ring hover:text-foreground inline-flex min-h-11 min-w-0 items-center rounded-sm transition-colors focus-visible:ring-2 focus-visible:outline-none md:min-h-0"
            >
              <span className="truncate">{item.label}</span>
            </Link>
          </li>
        ))}
      </ol>
    </nav>
  );
}
