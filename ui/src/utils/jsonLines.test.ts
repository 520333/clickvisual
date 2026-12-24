{
  const { readJSONLines } = require("./jsonLines");

  const read = async (chunks: Uint8Array[]) => {
    let index = 0;
    const body = {
      getReader: () => ({
        read: async () =>
          index < chunks.length
            ? { done: false, value: chunks[index++] }
            : { done: true, value: undefined },
      }),
    };
    const lines: any[] = [];
    await readJSONLines(body, (line: any) => lines.push(line));
    return lines;
  };

  describe("readJSONLines", () => {
    it("joins lines and characters split over chunks", async () => {
      const bytes = new TextEncoder().encode(
        '{"a":"错误"}\n\n{"a":2}\n{"a":3}'
      );
      const single = Array.from(bytes, (byte) => new Uint8Array([byte]));
      const expected = [{ a: "错误" }, { a: 2 }, { a: 3 }];
      expect(await read(single)).toEqual(expected);
      expect(await read([bytes])).toEqual(expected);
      expect(await read([])).toEqual([]);
    });
  });
}
