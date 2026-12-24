/** Calls onLine for every line of a response as soon as it is complete. */
export const readJSONLines = async <T>(
  body: ReadableStream<Uint8Array>,
  onLine: (value: T) => void
) => {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let rest = "";
  const flush = (text: string) => {
    if (text.trim()) {
      onLine(JSON.parse(text));
    }
  };
  for (;;) {
    const { done, value } = await reader.read();
    // a chunk can end in the middle of a line or of a character
    rest += decoder.decode(value, { stream: !done });
    const lines = rest.split("\n");
    rest = done ? "" : lines.pop() ?? "";
    lines.forEach(flush);
    if (done) {
      return;
    }
  }
};
