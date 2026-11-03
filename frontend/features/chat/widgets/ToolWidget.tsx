"use client";

import { CardsWidget } from "./CardsWidget";
import { ChartWidget } from "./ChartWidget";
import { ConnectWidget } from "./ConnectWidget";
import { FileWidget } from "./FileWidget";
import { TableWidget } from "./TableWidget";
import type { Widget } from "./schema";

export function ToolWidget({ widget }: { widget: Widget }) {
  return (
    <div className="mt-2 max-w-full min-w-0">
      {widget.type === "table" && <TableWidget widget={widget} />}
      {widget.type === "cards" && <CardsWidget widget={widget} />}
      {widget.type === "file" && <FileWidget widget={widget} />}
      {widget.type === "connect" && <ConnectWidget widget={widget} />}
      {widget.type === "chart" && <ChartWidget widget={widget} />}
    </div>
  );
}
