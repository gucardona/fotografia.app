import { screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { describe, expect, it } from "vitest";
import { galleryApi } from "../test/gallery";
import { renderApp } from "../test/fixtures";
import { Folder } from "./Folder";
import { Gallery } from "./Gallery";

describe("Gallery", () => {
  it("lists the events under their year, with the photo count and a link to each", async () => {
    galleryApi();
    renderApp(<Gallery />);
    expect(await screen.findByRole("heading", { name: "2026" })).toBeTruthy();
    const link = screen.getByRole("link", { name: /Serra Catarinense/ });
    expect(link.getAttribute("href")).toBe("/pasta/2");
    expect(link.textContent).toContain("3");
    expect(screen.getByRole("link", { name: /Faixa Preta/ })).toBeTruthy();
  });
});

describe("Folder", () => {
  const renderFolder = () =>
    renderApp(<Routes><Route path="/pasta/:id" element={<Folder />} /></Routes>, undefined, "/pasta/2");

  it("groups the photos by day with a heading each and loads the small thumbnail lazily, named by the file", async () => {
    galleryApi();
    renderFolder();
    expect(await screen.findByRole("heading", { name: "Serra Catarinense" })).toBeTruthy();
    const days = await screen.findAllByRole("heading", { level: 2 });
    expect(days.map((h) => h.textContent)).toEqual(["6 de setembro de 2026", "7 de setembro de 2026", "Sem data"]);
    const img = screen.getByRole("img", { name: "rio.jpg" });
    expect(img.getAttribute("src")).toBe("/api/assets/1/thumb/small");
    expect(img.getAttribute("loading")).toBe("lazy");
    const first = within(screen.getByRole("list", { name: "6 de setembro de 2026" })).getAllByRole("button");
    expect(first.map((b) => b.getAttribute("aria-label") ?? b.textContent)).toEqual(["Abrir a.jpg", "Abrir rio.jpg"]);
  });

  it("opens a photo in the viewer with its ISO, shutter and lens, and says only that it has a location", async () => {
    galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "rio.jpg" });
    expect(await within(viewer).findByText("ISO 400")).toBeTruthy();
    expect(within(viewer).getByText("1/250 s")).toBeTruthy();
    expect(within(viewer).getByText("f/2.8")).toBeTruthy();
    expect(within(viewer).getByText("FE 35mm F1.8")).toBeTruthy();
    expect(within(viewer).getByText("Tem localização")).toBeTruthy();
    expect(within(viewer).getByRole("img", { name: "rio.jpg" }).getAttribute("src")).toBe("/api/assets/1/thumb/large");
    expect(within(viewer).getByRole("link", { name: "Baixar original" }).getAttribute("href")).toBe("/api/assets/1/download");
  });

  it("moves between photos with the buttons and the arrow keys, and stops at the ends", async () => {
    galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir a.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "a.jpg" });
    expect((within(viewer).getByRole("button", { name: "Foto anterior" }) as HTMLButtonElement).disabled).toBe(true);
    within(viewer).getByRole("button", { name: "Próxima foto" }).click();
    expect(await screen.findByRole("dialog", { name: "rio.jpg" })).toBeTruthy();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft" }));
    expect(await screen.findByRole("dialog", { name: "a.jpg" })).toBeTruthy();
  });

  it("toggles the favorite and tells the API", async () => {
    const { fetch } = galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "rio.jpg" });
    const fav = await within(viewer).findByRole("button", { name: "Favorita" });
    expect(fav.getAttribute("aria-pressed")).toBe("false");
    fav.click();
    await within(viewer).findByRole("button", { name: "Favorita", pressed: true });
    const call = fetch.mock.calls.find(([, init]) => init?.method === "PATCH")!;
    expect(call[0]).toBe("/api/assets/1");
    expect(JSON.parse(call[1]!.body as string)).toEqual({ favorite: true });
  });

  it("shows a video by its frame with a download and no player", async () => {
    galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir c.mp4" })).click();
    const viewer = await screen.findByRole("dialog", { name: "c.mp4" });
    expect(await within(viewer).findByRole("link", { name: "Baixar original" })).toBeTruthy();
    expect(viewer.querySelector("video")).toBeNull();
  });

  it("adds the photo to an album chosen in a sheet", async () => {
    const { fetch } = galleryApi(undefined, [{ id: 5, name: "Favoritas", count: 0, cover_asset_id: null }]);
    const { toast } = renderFolder();
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "rio.jpg" });
    (await within(viewer).findByRole("button", { name: "Adicionar a um álbum" })).click();
    const sheet = await screen.findByRole("dialog", { name: "Adicionar a um álbum" });
    within(sheet).getByRole("button", { name: /Favoritas/ }).click();
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Foto adicionada a Favoritas"));
    const post = fetch.mock.calls.find(([u, init]) => u === "/api/albums/5/assets" && init?.method === "POST")!;
    expect(JSON.parse(post[1]!.body as string)).toEqual({ asset_id: 1 });
  });
});
