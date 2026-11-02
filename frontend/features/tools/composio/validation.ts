export const COMPOSIO_MAX_TOOLKITS = 10;
export const COMPOSIO_TOOLKIT_PATTERN = /^[a-z0-9_]{1,64}$/;
export const COMPOSIO_KEY_MAX_BYTES = 4096;
export function validComposioKey(value: string) {
  return (
    value.trim().length > 0 &&
    new TextEncoder().encode(value).length <= COMPOSIO_KEY_MAX_BYTES &&
    ![...value].some((character) => character !== "\t" && (character < " " || character === "\u007f"))
  );
}
