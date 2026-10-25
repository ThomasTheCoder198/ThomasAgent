/**
 * When the budget day turns over. Always shown in UTC (D3): the cap resets at 00:00 UTC whatever the viewer's zone,
 * and "00:00 UTC" cannot be misread as the viewer's own midnight.
 */
export function formatResetsAt(iso: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone: "UTC",
    timeZoneName: "short",
  }).format(new Date(iso));
}
