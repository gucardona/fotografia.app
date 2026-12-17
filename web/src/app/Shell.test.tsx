import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it, vi } from "vitest";
import { admin, mockFetch } from "../test/fixtures";
import { App } from "./App";

class FakeEventSource {
  onmessage = null;
  onopen = null;
  onerror = null;
  readyState = 0;
  close() {}
}

function renderAt(route: string) {
  vi.stubGlobal("EventSource", FakeEventSource);
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[route]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const signedIn = () => mockFetch((url) => (url === "/api/me" ? { body: { user: admin } } : url === "/api/folders" || url === "/api/albums" ? { body: [] } : { status: 404 }));
const signedOut = () => mockFetch({ status: 401, body: { error: { code: "unauthenticated", message: "Faça login para continuar" } } });

describe("the app shell", () => {
  it("shows an empty Galeria with the five destinations, on the sidebar and the tab bar", async () => {
    signedIn();
    renderAt("/");
    expect(await screen.findByRole("heading", { name: "Galeria" })).toBeTruthy();
    expect(await screen.findByText("Nenhuma foto ainda.")).toBeTruthy();
    for (const nav of screen.getAllByRole("navigation", { name: "Navegação" })) {
      expect(within(nav).getAllByRole("link").map((a) => a.textContent)).toEqual(["Galeria", "Fotos", "Álbuns", "Links", "Lixeira"]);
    }
  });

  it("reaches Ajustes only through the avatar, and the + opens the upload sheet", async () => {
    signedIn();
    renderAt("/");
    await screen.findByRole("heading", { name: "Galeria" });
    expect(screen.getAllByRole("link", { name: "Ajustes" }).length).toBeGreaterThan(0); // the sidebar profile and the page bar avatar
    screen.getAllByRole("button", { name: "Enviar fotos" })[0].click();
    expect(await screen.findByRole("dialog", { name: "Enviar fotos" })).toBeTruthy();
    for (const nav of screen.getAllByRole("navigation", { name: "Navegação" })) {
      expect(within(nav).queryByRole("link", { name: "Ajustes" })).toBeNull();
    }
  });

  it("marks the current destination", async () => {
    signedIn();
    renderAt("/albuns");
    await screen.findByRole("heading", { name: "Álbuns" });
    const current = screen.getAllByRole("link", { current: "page" });
    expect(current.length).toBeGreaterThan(0);
    for (const a of current) expect(a.textContent).toBe("Álbuns");
  });

  it("sends a visitor without a session to the login", async () => {
    signedOut();
    renderAt("/");
    expect(await screen.findByRole("button", { name: "Entrar" })).toBeTruthy();
  });

  it("signs out from Ajustes and lands on the login", async () => {
    const fetch = mockFetch((url) => (url === "/api/me" ? { body: { user: admin } } : { status: 204 }));
    renderAt("/ajustes");
    (await screen.findByRole("button", { name: "Sair" })).click();
    expect(await screen.findByRole("button", { name: "Entrar" })).toBeTruthy();
    expect(fetch.mock.calls.some(([u, init]) => u === "/api/session" && init?.method === "DELETE")).toBe(true);
  });
});
