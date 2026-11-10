export type StreamChunk = Record<string, unknown> & { type: string };
const SSE_DONE = "[DONE]";

/** A trailing, unterminated frame is deliberately discarded on disconnect. */
export async function readSSE(
  body: ReadableStream<Uint8Array>,
  onChunk: (chunk: StreamChunk) => void,
  signal?: AbortSignal,
): Promise<void> {
  const decoder = new TextDecoder();
  const decoded = typeof TextDecoderStream !== "undefined";
  const reader = decoded
    ? body
        .pipeThrough(new TextDecoderStream() as unknown as ReadableWritablePair<string, Uint8Array>)
        .getReader()
    : body.getReader();
  let buffer = "";
  let data: string[] = [];
  let ended = false;
  const abort = () => {
    void reader.cancel().catch(() => undefined);
  };
  signal?.addEventListener("abort", abort, { once: true });
  try {
    while (!ended && !signal?.aborted) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += typeof value === "string" ? value : decoder.decode(value, { stream: true });
      let newline: number;
      while ((newline = buffer.search(/[\r\n]/)) >= 0) {
        // Wait for the next byte to distinguish CRLF from a lone CR.
        if (buffer[newline] === "\r" && newline === buffer.length - 1) break;
        const line = buffer.slice(0, newline);
        const delimiter =
          buffer[newline] === "\r" && buffer[newline + 1] === "\n"
            ? "\r\n"
            : (buffer[newline] ?? "");
        buffer = buffer.slice(newline + delimiter.length);
        if (line === "") {
          if (!data.length) continue;
          const payload = data.join("\n");
          data = [];
          if (payload === SSE_DONE) {
            ended = true;
            break;
          }
          const chunk: unknown = JSON.parse(payload);
          if (
            chunk &&
            typeof chunk === "object" &&
            "type" in chunk &&
            typeof chunk.type === "string"
          ) {
            onChunk(chunk as StreamChunk);
          }
        } else if (line.startsWith("data:")) {
          data.push(line.slice("data:".length).replace(/^ /, ""));
        }
      }
    }
  } finally {
    signal?.removeEventListener("abort", abort);
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}
