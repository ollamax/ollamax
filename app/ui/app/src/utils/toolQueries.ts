import type { Message as MessageType, ToolCall } from "@/gotypes";

// Caches parsed arguments strings -> query so streaming updates to the last
// message never re-run JSON.parse on every historical tool call.
const MAX_ARG_CACHE = 512;
const argCache = new Map<string, string>();

export function parseToolQueryCandidate(rawArgs: string): string {
  if (argCache.has(rawArgs)) return argCache.get(rawArgs)!;
  let candidate = "";
  try {
    const args = JSON.parse(rawArgs || "{}") as {
      query?: unknown;
      url?: unknown;
    };
    candidate =
      typeof args.query === "string" && args.query.trim()
        ? String(args.query).trim()
        : typeof args.url === "string" && args.url.trim()
          ? String(args.url).trim()
          : "";
  } catch {
    candidate = "";
  }
  if (argCache.size >= MAX_ARG_CACHE) {
    const oldest = argCache.keys().next().value;
    if (oldest !== undefined) argCache.delete(oldest);
  }
  argCache.set(rawArgs, candidate);
  return candidate;
}

export function computeLastToolQueries(
  messages: MessageType[],
): (string | undefined)[] {
  const queries: (string | undefined)[] = [];
  let lastQuery: string | undefined = undefined;
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i];
    const toolCalls: ToolCall[] | undefined = Array.isArray(m?.tool_calls)
      ? m.tool_calls
      : m?.tool_call
        ? [m.tool_call]
        : undefined;
    if (toolCalls) {
      for (const tc of toolCalls) {
        const name = tc?.function?.name;
        if (name === "web_search" || name === "web_fetch") {
          const candidate = parseToolQueryCandidate(
            tc.function.arguments || "{}",
          );
          if (candidate) lastQuery = candidate;
        }
      }
    }
    queries.push(lastQuery);
  }
  return queries;
}
