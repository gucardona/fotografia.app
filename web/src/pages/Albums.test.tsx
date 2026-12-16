import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { describe, expect, it } from "vitest";
import { galleryApi } from "../test/gallery";
import { renderApp } from "../test/fixtures";
import { Album } from "./Album";
import { Albums } from "./Albums";

const existing = () => [{ id: 5, name: "Favoritas", count: 2, cover_asset_id: 1 }];

describe("Albums", () => {
  it("lists the albums with their size", async () => {
    galleryApi(undefined, existing());
    renderApp(<Albums />);
    const row = await screen.findByRole("link", { name: /Favoritas/ });
    expect(row.getAttribute("href")).toBe("/albuns/5");
    expect(row.textContent).toContain("2");
  });

  it("says what an album is when there is none", async () => {
    galleryApi();
    renderApp(<Albums />);
    expect(await screen.findByText(/Nenhum álbum ainda/)).toBeTruthy();
  });

  it("creates an album from a sheet", async () => {
    const { fetch } = galleryApi();
    renderApp(<Albums />);
    (await screen.findByRole("button", { name: "Novo álbum" })).click();
    const sheet = await screen.findByRole("dialog", { name: "Novo álbum" });
    fireEvent.change(within(sheet).getByLabelText("Nome do álbum"), { target: { value: "Serra" } });
    within(sheet).getByRole("button", { name: "Criar" }).click();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/albums" && init?.method === "POST" && JSON.parse(init.body as string).name === "Serra")).toBe(true));
  });
});

describe("Album", () => {
  const renderAlbum = () => renderApp(<Routes><Route path="/albuns/:id" element={<Album />} /></Routes>, undefined, "/albuns/5");

  it("shows the album's photos and deletes it only after the second click", async () => {
    const { fetch } = galleryApi(undefined, existing());
    renderAlbum();
    expect(await screen.findByRole("heading", { name: "Favoritas" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Abrir rio.jpg" })).toBeTruthy();
    screen.getByRole("button", { name: "Excluir álbum" }).click();
    expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
    (await screen.findByRole("button", { name: "Confirmar exclusão" })).click();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/albums/5" && init?.method === "DELETE")).toBe(true));
  });

  it("renames it from a sheet", async () => {
    const { fetch } = galleryApi(undefined, existing());
    renderAlbum();
    (await screen.findByRole("button", { name: "Renomear" })).click();
    const sheet = await screen.findByRole("dialog", { name: "Renomear álbum" });
    fireEvent.change(within(sheet).getByLabelText("Nome do álbum"), { target: { value: "Serra" } });
    within(sheet).getByRole("button", { name: "Salvar" }).click();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/albums/5" && init?.method === "PATCH")).toBe(true));
  });
});
