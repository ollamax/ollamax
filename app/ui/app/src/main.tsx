import "./webviewBridge";
import { StrictMode } from "react";
import ReactDOM from "react-dom/client";
import { RouterProvider, createRouter } from "@tanstack/react-router";
import { QueryClientProvider } from "@tanstack/react-query";
import { routeTree } from "./routeTree.gen";
import { queryClient } from "./lib/queryClient";
import { prefetchStoreHome } from "./lib/storeQueries";
import { userQueryOptions } from "./hooks/useUser";
import { StreamingProvider } from "./contexts/StreamingContext";
import { AppErrorBoundary } from "./components/AppErrorBoundary";

void queryClient.prefetchQuery(userQueryOptions);

// Warm the model store's first page after startup, so opening the store
// renders from cache instead of waiting on ModelScope.
window.setTimeout(() => {
  void prefetchStoreHome(queryClient);
}, 2500);

const router = createRouter({
  routeTree,
  context: { queryClient },
});

// Register the router instance for type safety
declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

const rootElement = document.getElementById("root")!;
if (!rootElement.innerHTML) {
  const root = ReactDOM.createRoot(rootElement);
  root.render(
    <AppErrorBoundary>
      <StrictMode>
        <QueryClientProvider client={queryClient}>
          <StreamingProvider>
            <RouterProvider router={router} />
          </StreamingProvider>
        </QueryClientProvider>
      </StrictMode>
    </AppErrorBoundary>,
  );
}
