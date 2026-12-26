import {
  infiniteQueryOptions,
  keepPreviousData,
  type QueryClient,
} from "@tanstack/react-query";
import { searchStore, type StoreModel } from "@/api";

// Keep in sync with the backend search cache TTL (modelstore.searchCacheTTL).
export const STORE_SEARCH_STALE_MS = 3 * 60_000;

// Server-backed model list with pagination. Cached across page switches so
// reopening the store renders instantly; stale entries refetch in background.
export function storeSearchQueryOptions(query: string, owner = "") {
  return infiniteQueryOptions({
    queryKey: ["store", "search", query, owner] as const,
    queryFn: ({ pageParam }) => searchStore(query, pageParam, owner),
    initialPageParam: 1,
    getNextPageParam: (lastPage, allPages) => {
      const loaded = allPages.reduce(
        (count, page) => count + page.models.length,
        0,
      );
      return loaded < lastPage.total ? allPages.length + 1 : undefined;
    },
    placeholderData: keepPreviousData,
    staleTime: STORE_SEARCH_STALE_MS,
    retry: 1,
  });
}

// Instant local filtering while the user types (before the debounced server
// query settles). Matches the same fields the store UI shows.
export function filterStoreModels(
  models: StoreModel[],
  query: string,
): StoreModel[] {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return models;
  return models.filter((model) => {
    const haystack = [model.name, model.id, model.description ?? ""]
      .join("\n")
      .toLowerCase();
    return tokens.every((token) => haystack.includes(token));
  });
}

// Called once after startup so opening the model store hits a warm cache.
export function prefetchStoreHome(queryClient: QueryClient): Promise<void> {
  return queryClient.prefetchInfiniteQuery(storeSearchQueryOptions(""));
}
