import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { item } from "../test/gallery";
import { mockFetch, renderApp } from "../test/fixtures";
import { Fotos } from "./Fotos";

const photos = [item(5, "novo.jpg", "2026-12-01T09:00:00"), item(1, "rio.jpg", "2026-09-06T11:00:00"), item(9, "sem-data.jpg", null)];
const facets = { cameras: [{ value: "SONY ILCE-7M4", count: 3 }, { value: "Canon EOS R6", count: 1 }], lenses: [{ value: "FE 35mm F1.8", count: 3 }], labels: [{ value: "Vermelho", count: 2 }] };

function Where() {
  const l = useLocation();
  return <output aria-label="local">{l.pathname + l.search}</output>;
}

/** Answers the timeline from `assets` and the facets; `seen` holds every URL asked for. */
function api(assets = photos) {
  const seen: string[] = [];
  mockFetch((url) => {
    seen.push(url);
    if (url === "/api/assets/facets") return { body: facets };
    if (url.startsWith("/api/assets?")) return { body: { assets, next_cursor: null, counts: { edited: assets.length, unedited: 0 } } };
    return { status: 404 };
  });
  return seen;
}
const renderFotos = (route = "/fotos") => renderApp(<><Where /><Fotos /></>, undefined, route);

afterEach(() => vi.unstubAllGlobals());

describe("Fotos", () => {
  it("lists every photo by day, newest first, with the folder day as the fallback heading", async () => {
    api();
    renderFotos();
    const days = await screen.findAllByRole("heading", { level: 2 });
    expect(days.map((h) => h.textContent)).toEqual(["1 de dezembro de 2026", "6 de setembro de 2026", "Sem data"]);
  });

  it("puts a file with no camera date under its folder's day", async () => {
    api([item(7, "export.jpg", null, { day: "2026-09-06" })]);
    renderFotos();
    expect((await screen.findAllByRole("heading", { level: 2 })).map((h) => h.textContent)).toEqual(["6 de setembro de 2026"]);
  });

  it("fills the camera and lens menus from the facets, with Todas first", async () => {
    api();
    renderFotos();
    const camera = (await screen.findByLabelText("Câmera")) as HTMLSelectElement;
    await waitFor(() => expect(camera.options.length).toBe(3));
    expect([...camera.options].map((o) => o.textContent)).toEqual(["Todas", "SONY ILCE-7M4 (3)", "Canon EOS R6 (1)"]);
    expect([...(screen.getByLabelText("Lente") as HTMLSelectElement).options].map((o) => o.textContent)).toEqual(["Todas", "FE 35mm F1.8 (3)"]);
    expect([...(screen.getByLabelText("Tipo") as HTMLSelectElement).options].map((o) => o.textContent)).toEqual(["Fotos e vídeos", "Só fotos", "Só vídeos"]);
  });

  it("writes each filter to the URL and asks again with it", async () => {
    const seen = api();
    renderFotos();
    await screen.findByRole("button", { name: "Abrir rio.jpg" });
    fireEvent.change(screen.getByLabelText("De"), { target: { value: "2026-09-01" } });
    fireEvent.change(screen.getByLabelText("Tipo"), { target: { value: "photo" } });
    screen.getByRole("switch", { name: "Só favoritas" }).click();
    await waitFor(() => expect(screen.getByLabelText("local").textContent).toBe("/fotos?from=2026-09-01&kind=photo&favorite=1"));
    await waitFor(() => expect(seen).toContain("/api/assets?from=2026-09-01&kind=photo&favorite=1&edited=1&cursor="));
  });

  it("offers Estrelas and Cor, and writes them to the URL and the request", async () => {
    const seen = api();
    renderFotos();
    await screen.findByRole("button", { name: "Abrir rio.jpg" });
    const stars = screen.getByLabelText("Estrelas") as HTMLSelectElement;
    expect([...stars.options].map((o) => o.textContent)).toEqual(["Todas", "1 ou mais", "2 ou mais", "3 ou mais", "4 ou mais", "5"]);
    const color = (await screen.findByLabelText("Cor")) as HTMLSelectElement;
    await waitFor(() => expect([...color.options].map((o) => o.textContent)).toEqual(["Todas", "Vermelho (2)"]));
    fireEvent.change(stars, { target: { value: "3" } });
    fireEvent.change(color, { target: { value: "Vermelho" } });
    await waitFor(() => expect(screen.getByLabelText("local").textContent).toBe("/fotos?rating_min=3&label=Vermelho"));
    await waitFor(() => expect(seen).toContain("/api/assets?rating_min=3&label=Vermelho&edited=1&cursor="));
  });

  it("reads the filters from the URL, so a reload or a shared link keeps them", async () => {
    const seen = api();
    renderFotos("/fotos?camera=Canon+EOS+R6&to=2026-10-01");
    await screen.findByRole("button", { name: "Abrir rio.jpg" });
    expect((screen.getByLabelText("Até") as HTMLInputElement).value).toBe("2026-10-01");
    await waitFor(() => expect((screen.getByLabelText("Câmera") as HTMLSelectElement).value).toBe("Canon EOS R6"));
    expect(seen).toContain("/api/assets?to=2026-10-01&camera=Canon+EOS+R6&edited=1&cursor=");
  });

  it("says there are no photos yet, and offers no Limpar filtros while nothing is set", async () => {
    api([]);
    renderFotos();
    expect(await screen.findByText("Nenhuma foto ainda. Envie fotos ou indexe o armazenamento em Ajustes.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Limpar filtros" })).toBeNull();
  });

  it("says no photo matches the filters, and Limpar filtros removes them", async () => {
    api([]);
    renderFotos("/fotos?kind=video&favorite=1");
    expect(await screen.findByText("Nenhuma foto com esses filtros.")).toBeTruthy();
    screen.getByRole("button", { name: "Limpar filtros" }).click();
    await waitFor(() => expect(screen.getByLabelText("local").textContent).toBe("/fotos"));
    expect(await screen.findByText("Nenhuma foto ainda. Envie fotos ou indexe o armazenamento em Ajustes.")).toBeTruthy();
  });

  it("opens the viewer without losing the filters", async () => {
    api();
    renderFotos("/fotos?kind=photo");
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    await screen.findByRole("dialog", { name: "rio.jpg" });
    expect(screen.getByLabelText("local").textContent).toBe("/fotos?kind=photo&foto=1");
  });

  it("collapses the filters behind a Filtros button on a phone", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: true, media: query, addEventListener() {}, removeEventListener() {} }));
    api();
    renderFotos();
    expect(screen.queryByLabelText("Câmera")).toBeNull();
    screen.getByRole("button", { name: "Filtros" }).click();
    const sheet = await screen.findByRole("dialog", { name: "Filtros" });
    expect(within(sheet).getByLabelText("Câmera")).toBeTruthy();
  });
});
