import { describe, expect, it, vi } from "vitest";
import { SyntaxHighlightCache, type TokenPicker } from "./syntaxHighlight";

function makePicker(): {
  picker: TokenPicker;
  calls: ReturnType<typeof vi.fn>;
} {
  const calls = vi.fn(
    (code: string, _lang: string, theme: "light" | "dark") => [
      code.split("").map((ch) => ({
        content: ch,
        color: theme === "light" ? "#111111" : "#eeeeee",
      })),
    ],
  );
  return { picker: calls, calls };
}

describe("SyntaxHighlightCache", () => {
  it("computes once and serves cached tokens afterwards", () => {
    const { picker, calls } = makePicker();
    const cache = new SyntaxHighlightCache(picker);
    const code = "const a = 1;";

    // Streaming phase: peek only, never computes.
    expect(cache.peek("ts", code)).toBeNull();
    expect(calls).toHaveBeenCalledTimes(0);

    const first = cache.compute("ts", code);
    expect(calls).toHaveBeenCalledTimes(2); // one light + one dark pass, once
    const second = cache.compute("ts", code);
    expect(calls).toHaveBeenCalledTimes(2); // cache hit, zero WASM calls
    expect(second).toBe(first);
  });

  it("combines light/dark colors via CSS light-dark()", () => {
    const { picker } = makePicker();
    const cache = new SyntaxHighlightCache(picker);
    const result = cache.compute("go", "x")!;
    expect(result[0][0].content).toBe("x");
    expect(result[0][0].color).toBe("light-dark(#111111, #eeeeee)");
  });

  it("negative-caches unsupported languages so errors never repeat", () => {
    const picker = vi.fn(() => {
      throw new Error("unsupported lang");
    });
    const cache = new SyntaxHighlightCache(picker as unknown as TokenPicker);
    expect(cache.compute("made-up-lang", "abc")).toBeNull();
    expect(cache.compute("made-up-lang", "abc")).toBeNull();
    expect(picker).toHaveBeenCalledTimes(1);
  });

  it("evicts oldest entries beyond the LRU cap", () => {
    const { picker } = makePicker();
    const cache = new SyntaxHighlightCache(picker, 4);
    for (let i = 0; i < 10; i++) {
      cache.compute("ts", `code-${i}`);
    }
    expect(cache.size).toBe(4);
  });
});
