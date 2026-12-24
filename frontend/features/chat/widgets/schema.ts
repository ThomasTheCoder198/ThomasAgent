import { z } from "zod";

const WIDGET_LIMITS = { rows: 200, items: 50, chartPoints: 500 } as const;
const HTTPS_PROTOCOL = "https:";
/** `rel` for every link a tool output supplies: no opener, no referrer, no ranking credit. */
export const WIDGET_LINK_REL = "noopener noreferrer nofollow";

export function safeWidgetUrl(value: string): string | undefined {
  try {
    return new URL(value).protocol === HTTPS_PROTOCOL ? value : undefined;
  } catch {
    return undefined;
  }
}

const url = z.string().transform(safeWidgetUrl);
const table = z
  .object({
    type: z.literal("table"),
    columns: z.array(z.object({ key: z.string().min(1), label: z.string() })).min(1),
    rows: z.array(z.record(z.string(), z.unknown())),
  })
  .transform((data) => ({
    ...data,
    rows: data.rows.slice(0, WIDGET_LIMITS.rows),
    omitted: Math.max(0, data.rows.length - WIDGET_LIMITS.rows),
  }));
const cards = z
  .object({
    type: z.literal("cards"),
    items: z.array(
      z.object({
        title: z.string(),
        subtitle: z.string().optional(),
        url: url.optional(),
        image: url.optional(),
      }),
    ),
  })
  .transform((data) => ({
    ...data,
    items: data.items.slice(0, WIDGET_LIMITS.items),
    omitted: Math.max(0, data.items.length - WIDGET_LIMITS.items),
  }));
const file = z.object({
  type: z.literal("file"),
  name: z.string(),
  url,
  mimeType: z.string().optional(),
  sizeBytes: z.number().int().nonnegative().optional(),
});
const chart = z
  .object({
    type: z.literal("chart"),
    kind: z.enum(["bar", "line"]),
    x: z.array(z.string()).min(1).max(WIDGET_LIMITS.chartPoints),
    series: z
      .array(
        z.object({ name: z.string(), values: z.array(z.number().finite()).max(WIDGET_LIMITS.chartPoints) }),
      )
      .min(1)
      .max(WIDGET_LIMITS.chartPoints),
  })
  .refine(
    (data) =>
      data.x.length * data.series.length <= WIDGET_LIMITS.chartPoints &&
      data.series.every((series) => series.values.length === data.x.length),
  );

const connect = z.object({
  type: z.literal("connect"),
  toolkit: z.string(),
  url,
  expiresAt: z.iso.datetime({ offset: true }),
});

const widgetSchema = z.union([table, cards, file, connect, chart]);
export type Widget = z.infer<typeof widgetSchema>;
export type WidgetOf<T extends Widget["type"]> = Extract<Widget, { type: T }>;

/** Tool output is untrusted data; unknown types stay on the generic summary path. */
export function parseWidget(value: unknown): Widget | undefined {
  const parsed = widgetSchema.safeParse(value);
  return parsed.success ? parsed.data : undefined;
}
