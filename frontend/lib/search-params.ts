/** A repeated query parameter arrives as an array; neither value is what a link from this app would carry. */
export const singleParam = (value: string | string[] | undefined) =>
  typeof value === "string" ? value : undefined;
