import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Share } from "../api/types";
import { mockFetch, renderApp } from "../test/fixtures";
import { Links } from "./Links";

const share = (over: Partial<Share>): Share => ({
  id: 1, target_type: "folder", target_id: 3, target_name: "2026-09-06_Rio-do-Rastro", created_at: "2026-12-16T12:00:00Z", expires_at: null, revoked_at: null,
  has_password: false, can_download: "none", strip_gps: true, ...over,
});

function linksApi(list: Share[]) {
  return mockFetch((url, init) => {
    if (url === "/api/shares" && init.method === "GET") return { body: list };
    if (/^\/api\/shares\/\d+$/.test(url) && init.method === "DELETE") return { status: 204 };
    return { status: 404 };
  });
}

describe("Links", () => {
  it("lists each link with what it allows, and never an address", async () => {
    linksApi([
      share({ id: 3, has_password: true, can_download: "original", expires_at: "2099-01-01T00:00:00Z" }),
      share({ id: 2, target_type: "album", target_name: "Favoritas", can_download: "jpeg", strip_gps: false, expires_at: "2020-01-01T00:00:00Z" }),
      share({ id: 1, target_type: "asset", target_name: "a.jpg", revoked_at: "2026-12-16T13:00:00Z" }),
    ]);
    renderApp(<Links />);
    expect(await screen.findByText("Pasta · Senha · Original · Sem localização · Expira em 1 de jan. de 2099")).toBeTruthy();
    expect(screen.getByText("Álbum · JPEG · Expirado")).toBeTruthy();
    expect(screen.getByText("Foto · Só ver · Revogado")).toBeTruthy();
    expect(screen.getAllByRole("button", { name: /^Revogar/ })).toHaveLength(2); // a revoked link has nothing left to revoke
    expect(screen.queryByText(/\/s\//)).toBeNull();
  });

  it("says there are no links yet", async () => {
    linksApi([]);
    renderApp(<Links />);
    expect(await screen.findByText("Nenhum link ainda.")).toBeTruthy();
  });

  it("revokes only after the second step", async () => {
    const fetch = linksApi([share({})]);
    renderApp(<Links />);
    await userEvent.click(await screen.findByRole("button", { name: "Revogar o link de Rio do Rastro" }));
    expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Confirmar a revogação do link de Rio do Rastro" }));
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/shares/1" && init?.method === "DELETE")).toBe(true));
  });
});
