// Syntax highlighting cache for streaming code blocks.
//
// Performance architecture:
// - During token streaming we DO NOT run Shiki at all (pure text renders in O(1)).
// - When highlighting runs (idle callback / after stream completes), results
//   are memoized in a bounded LRU cache keyed by (lang, code).
// - Light and dark colors are combined into a single CSS light-dark() color on
//   ONE <pre> tree, halving DOM span counts versus rendering two <pre> trees.

export interface RawToken {
  content: string;
  color?: string;
}

export type TokenPicker = (
  code: string,
  lang: string,
  theme: "light" | "dark",
) => RawToken[][];

export interface HighlightedToken {
  content: string;
  color?: string;
}

const MAX_ENTRIES = 128;

export class SyntaxHighlightCache {
  private cache = new Map<string, HighlightedToken[][] | null>();
  private picker: TokenPicker;
  private maxEntries: number;

  constructor(picker: TokenPicker, maxEntries = MAX_ENTRIES) {
    this.picker = picker;
    this.maxEntries = maxEntries;
  }

  get size(): number {
    return this.cache.size;
  }

  private key(lang: string, code: string): string {
    return `${lang}\u0000${code}`;
  }

  // Returns cached entry or null (not highlighted yet / unsupported language).
  peek(lang: string, code: string): HighlightedToken[][] | null {
    const key = this.key(lang, code);
    if (!this.cache.has(key)) return null;
    const value = this.cache.get(key) ?? null;
    // Refresh LRU order.
    this.cache.delete(key);
    this.cache.set(key, value);
    return value;
  }

  // Computes (once) and caches tokens. Returns null if highlighting fails.
  compute(lang: string, code: string): HighlightedToken[][] | null {
    const key = this.key(lang, code);
    if (this.cache.has(key)) {
      return this.peek(lang, code);
    }
    let result: HighlightedToken[][] | null = null;
    try {
      const light = this.picker(code, lang, "light");
      const dark = this.picker(code, lang, "dark");
      result = light.map((line, i) =>
        line.map((tok, j) => {
          const darkColor = dark[i]?.[j]?.color ?? tok.color;
          const lightColor = tok.color;
          const color =
            lightColor && darkColor
              ? lightColor === darkColor
                ? lightColor
                : `light-dark(${lightColor}, ${darkColor})`
              : lightColor || darkColor;
          return { content: tok.content, color };
        }),
      );
    } catch {
      // Negative-cache unsupported languages so we never retry per frame.
      result = null;
    }
    this.cache.set(key, result);
    if (this.cache.size > this.maxEntries) {
      const oldest = this.cache.keys().next().value;
      if (oldest !== undefined) this.cache.delete(oldest);
    }
    return result;
  }
}

export function runWhenIdle(fn: () => void): () => void {
  const w = globalThis as typeof globalThis & {
    requestIdleCallback?: (
      cb: () => void,
      opts?: { timeout: number },
    ) => number;
    cancelIdleCallback?: (id: number) => void;
  };
  if (typeof w.requestIdleCallback === "function") {
    const id = w.requestIdleCallback(fn, { timeout: 120 });
    return () => w.cancelIdleCallback?.(id);
  }
  const timer = setTimeout(fn, 16);
  return () => clearTimeout(timer);
}
