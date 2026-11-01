// Server rendering and hydration must use the same zone even when the operator is elsewhere.
export const formatCheckedAt = (value: string, locale: string) =>
  `${new Date(value).toLocaleString(locale, { timeZone: "UTC" })} UTC`;
