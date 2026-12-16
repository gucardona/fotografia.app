import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { ApiError } from "../api/client";
import { applyStoredTheme } from "../lib/theme";
import { App } from "./App";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // 4xx errors (expired session, no permission) do not improve by retrying
      retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
      refetchOnWindowFocus: false,
    },
  },
});

/** Starts the admin app: the signed-in screens and the login. */
export function boot(el: HTMLElement) {
  applyStoredTheme();
  createRoot(el).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </QueryClientProvider>
    </StrictMode>,
  );
}
