import { useTranslations } from "next-intl";

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import type { WidgetOf } from "./schema";

function cellText(value: unknown): string {
  if (value === undefined || value === null) return "";
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}

export function TableWidget({ widget }: { widget: WidgetOf<"table"> }) {
  const t = useTranslations("chat.widgets");
  return (
    <div>
      <div
        role="region"
        aria-label={t("table")}
        tabIndex={0}
        className="border-border focus-visible:outline-ring max-h-80 overflow-auto rounded-sm border focus-visible:outline-2 focus-visible:outline-offset-2 [&_[data-slot=table-container]]:overflow-visible"
      >
        <Table aria-label={t("table")}>
          <TableHeader className="bg-muted sticky top-0">
            <TableRow>
              {widget.columns.map((column, index) => (
                <TableHead key={index} scope="col">
                  {column.label}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {widget.rows.map((row, index) => (
              <TableRow key={index}>
                {widget.columns.map((column, columnIndex) => (
                  <TableCell key={columnIndex} className="max-w-xs min-w-24 break-words">
                    {cellText(Object.hasOwn(row, column.key) ? row[column.key] : undefined)}
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {widget.omitted > 0 && (
        <p className="text-muted-foreground mt-2 text-xs">{t("moreRows", { count: widget.omitted })}</p>
      )}
    </div>
  );
}
