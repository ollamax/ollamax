import { describe, expect, it, vi } from "vitest";
import type { Message as MessageType } from "@/gotypes";
import { computeLastToolQueries } from "./toolQueries";

describe("computeLastToolQueries", () => {
  it("carries last web tool query forward and tolerates bad JSON", () => {
    const uniq = "uniq-query-9871";
    const msgs = [
      { role: "user", content: "hi" },
      {
        role: "assistant",
        content: "",
        tool_calls: [
          {
            function: {
              name: "web_search",
              arguments: JSON.stringify({ query: uniq }),
            },
          },
        ],
      },
      { role: "assistant", content: "thinking" },
      {
        role: "assistant",
        content: "",
        tool_calls: [
          { function: { name: "web_search", arguments: "{broken" } },
        ],
      },
    ] as unknown as MessageType[];

    const q = computeLastToolQueries(msgs);
    expect(q).toEqual([undefined, uniq, uniq, uniq]);

    // Second computation with identical args must hit the argument cache
    // and not call JSON.parse again.
    const spy = vi.spyOn(JSON, "parse");
    const q2 = computeLastToolQueries(msgs);
    expect(q2).toEqual(q);
    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });
});
