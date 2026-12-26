import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("./ollamax-client", () => ({ ollamaxClient: {} }));

import type { StoreModel } from "@/api";
import {
  filterStoreModels,
  prefetchStoreHome,
  storeSearchQueryOptions,
} from "./storeQueries";

function model(over: Partial<StoreModel>): StoreModel {
  return {
    id: "owner/model",
    name: "Model",
    description: "",
    avatar: "",
    downloads: 0,
    stars: 0,
    storageSize: 0,
    tasks: [],
    libraries: [],
    tags: [],
    hasGGUF: false,
    ...over,
  };
}

describe("filterStoreModels", () => {
  const models = [
    model({
      id: "Qwen/Qwen3-8B",
      name: "Qwen3 8B",
      description: "chat model",
    }),
    model({
      id: "deepseek/DeepSeek-R1",
      name: "DeepSeek R1",
      description: "reasoning model",
    }),
  ];

  it("returns the same list for blank queries", () => {
    expect(filterStoreModels(models, "")).toBe(models);
    expect(filterStoreModels(models, "   ")).toBe(models);
  });

  it("matches name or id case-insensitively", () => {
    expect(filterStoreModels(models, "qwen").map((m) => m.id)).toEqual([
      "Qwen/Qwen3-8B",
    ]);
    expect(filterStoreModels(models, "R1").map((m) => m.id)).toEqual([
      "deepseek/DeepSeek-R1",
    ]);
  });

  it("requires every whitespace-separated token to match", () => {
    expect(
      filterStoreModels(models, "deepseek reasoning").map((m) => m.id),
    ).toEqual(["deepseek/DeepSeek-R1"]);
    expect(filterStoreModels(models, "qwen reasoning")).toEqual([]);
  });

  it("matches the description", () => {
    expect(filterStoreModels(models, "chat").map((m) => m.id)).toEqual([
      "Qwen/Qwen3-8B",
    ]);
  });
});

describe("storeSearchQueryOptions", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  type Page = { models: StoreModel[]; total: number };
  const start = model({ id: "owner/a" });
  const getNextPageParam = storeSearchQueryOptions("q")
    .getNextPageParam as unknown as (
    lastPage: Page,
    allPages: Page[],
    lastPageParam: number,
    allPageParams: number[],
  ) => number | undefined;

  it("computes the next page from loaded models vs total", () => {
    expect(
      getNextPageParam(
        { models: [start, start], total: 5 },
        [{ models: [start, start], total: 5 }],
        1,
        [1],
      ),
    ).toBe(2);
    expect(
      getNextPageParam(
        { models: [start, start], total: 5 },
        [
          { models: [start, start], total: 5 },
          { models: [start, start], total: 5 },
        ],
        2,
        [1, 2],
      ),
    ).toBe(3);
    expect(
      getNextPageParam(
        { models: [start, start], total: 2 },
        [{ models: [start, start], total: 2 }],
        1,
        [1],
      ),
    ).toBeUndefined();
  });

  it("prefetches the home page into the shared query cache", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          models: [model({ id: "a/b" }), model({ id: "c/d" })],
          total: 5,
        }),
        { status: 200 },
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    const client = new QueryClient();

    await prefetchStoreHome(client);

    const cached = client.getQueryData<{ pages: Page[] }>([
      "store",
      "search",
      "",
      "",
    ]);
    expect(cached?.pages[0]?.models).toHaveLength(2);
    expect(cached?.pages[0]?.total).toBe(5);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const requested = new URL(
      String(fetchMock.mock.calls[0][0]),
      "http://localhost",
    );
    expect(requested.pathname).toBe("/api/v1/store/search");
    expect(requested.searchParams.get("q")).toBe("");
    expect(requested.searchParams.get("page")).toBe("1");

    // A fresh read within the stale window is served from cache.
    await client.fetchInfiniteQuery(storeSearchQueryOptions(""));
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
