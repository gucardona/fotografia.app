import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactElement } from "react";
import { MemoryRouter } from "react-router";
import { vi } from "vitest";
import { Ctx, type AppCtx } from "../app/context";
import { ToastContext } from "../ui/Toast";

export const admin = { id: 1, name: "Admin" };

export function appCtx(over: Partial<AppCtx> = {}): AppCtx {
  return { user: admin, ...over };
}

/** Renders inside the app context, React Query and an in-memory router; `toast` is a spy that receives every toast. */
export function renderApp(ui: ReactElement, ctx: AppCtx = appCtx(), route: string | string[] = "/") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const toast = vi.fn();
  const r = render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[route].flat()} initialIndex={[route].flat().length - 1}>
        <ToastContext.Provider value={{ toast, current: null, dismiss: vi.fn(), pause: vi.fn() }}>
          <Ctx.Provider value={ctx}>{ui}</Ctx.Provider>
        </ToastContext.Provider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { ...r, toast };
}

type Reply = { status?: number; body?: unknown };

/** Replaces the global fetch; returns the mock so calls can be inspected. */
export function mockFetch(reply: Reply | ((url: string, init: RequestInit) => Reply) = {}) {
  const fn = vi.fn(async (url: string, init: RequestInit = {}) => {
    const r = typeof reply === "function" ? reply(url, init) : reply;
    const status = r.status ?? 200;
    return new Response(status === 204 ? null : JSON.stringify(r.body ?? {}), { status, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}

/** JSON body of the n-th call to fetch. */
export const bodyOf = (fn: ReturnType<typeof mockFetch>, call = 0) => JSON.parse(fn.mock.calls[call][1]!.body as string);
