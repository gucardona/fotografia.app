import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes, useLocation, useNavigate } from "react-router";
import { describe, expect, it } from "vitest";

/** Shows where the router is, with a Back button, so a test can see the history. */
function Where() {
  const l = useLocation();
  const navigate = useNavigate();
  return <><output aria-label="local">{l.pathname + l.search}</output><button type="button" onClick={() => navigate(-1)}>Voltar</button></>;
}
import { galleryApi, item, tree } from "../test/gallery";
import { mockFetch, renderApp } from "../test/fixtures";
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

  it("shows the stars and the color of a photo in the viewer, and a star badge on its tile", async () => {
    galleryApi([item(1, "rio.jpg", "2026-09-06T11:00:00", { rating: 3, label: "Vermelho" }), item(2, "a.jpg", "2026-09-06T10:00:00", { rating: 0 })]);
    renderFolder();
    const tile = await screen.findByRole("button", { name: "Abrir rio.jpg, 3 estrelas" });
    expect(within(tile).getByText("★3")).toBeTruthy();
    expect(within(screen.getByRole("button", { name: "Abrir a.jpg" })).queryByText(/★/)).toBeNull();
    tile.click();
    const viewer = await screen.findByRole("dialog", { name: "rio.jpg" });
    expect((await within(viewer).findByLabelText("3 de 5 estrelas")).textContent).toBe("★★★☆☆");
    expect(within(viewer).getByText("Vermelho")).toBeTruthy();
    expect(within(viewer).getByText("Vermelho").querySelector(".label-dot")?.getAttribute("style")).toContain("background");
  });

  it("shows no Avaliação or Cor when the photo has neither", async () => {
    galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "rio.jpg" });
    await within(viewer).findByText("ISO 400");
    expect(within(viewer).queryByText("Avaliação")).toBeNull();
    expect(within(viewer).queryByText("Cor")).toBeNull();
  });

  it("moves between photos with the buttons and the arrow keys, and stops at the ends", async () => {
    galleryApi();
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir a.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "a.jpg" });
    expect((within(viewer).getByRole("button", { name: "Foto anterior" }) as HTMLButtonElement).disabled).toBe(true);
    within(viewer).getByRole("button", { name: "Próxima foto" }).click();
    expect(await screen.findByRole("dialog", { name: "rio.jpg" })).toBeTruthy();
    // the key listener is re-bound by an effect after the photo changes: press until it is, instead of racing it
    await waitFor(() => {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft" }));
      expect(screen.getByRole("dialog", { name: "a.jpg" })).toBeTruthy();
    });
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
    (await screen.findByRole("button", { name: /^Abrir c\.mp4/ })).click();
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

  const renderWhere = (route: string | string[]) =>
    renderApp(<><Routes><Route path="/pasta/:id" element={<Folder />} /></Routes><Where /></>, undefined, route);
  const where = () => screen.getByLabelText("local").textContent;

  it("closing a photo opened from the app leaves no extra history entry: Back goes to the page before the folder", async () => {
    galleryApi();
    renderWhere(["/", "/pasta/2"]);
    (await screen.findByRole("button", { name: "Abrir rio.jpg" })).click();
    await screen.findByRole("dialog", { name: "rio.jpg" });
    expect(where()).toBe("/pasta/2?foto=1");
    (await screen.findByRole("button", { name: "Fechar" })).click();
    await waitFor(() => expect(where()).toBe("/pasta/2"));
    screen.getByRole("button", { name: "Voltar" }).click();
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("closing a deep-linked photo replaces the entry, so Back still goes to the previous page", async () => {
    galleryApi();
    renderWhere(["/", "/pasta/2?foto=1"]);
    (await screen.findByRole("button", { name: "Fechar" })).click();
    await waitFor(() => expect(where()).toBe("/pasta/2"));
    screen.getByRole("button", { name: "Voltar" }).click();
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("ignores arrows with a modifier key and while the album sheet is open", async () => {
    galleryApi(undefined, [{ id: 5, name: "Favoritas", count: 0, cover_asset_id: null }]);
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir a.jpg" })).click();
    await screen.findByRole("dialog", { name: "a.jpg" });
    for (const mod of ["altKey", "metaKey", "ctrlKey", "shiftKey"]) document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", [mod]: true }));
    expect(screen.getByRole("dialog", { name: "a.jpg" })).toBeTruthy();
    (await screen.findByRole("button", { name: "Adicionar a um álbum" })).click();
    await screen.findByRole("dialog", { name: "Adicionar a um álbum" });
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight" }));
    expect(screen.getByRole("dialog", { name: "a.jpg" })).toBeTruthy();
  });

  it("says so when the photo is not in the folder, with no arrows and no endless skeleton", async () => {
    galleryApi();
    renderApp(<Routes><Route path="/pasta/:id" element={<Folder />} /></Routes>, undefined, "/pasta/2?foto=99");
    expect(await screen.findByText("Esta foto não está mais disponível.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Próxima foto" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Foto anterior" })).toBeNull();
    expect(screen.getByRole("button", { name: "Fechar" })).toBeTruthy();
  });

  it("names a favorite and a video in the tile's label, after the file name", async () => {
    galleryApi([item(1, "a.jpg", "2026-09-06T10:00:00", { favorite: true }), item(3, "c.mp4", "2026-09-06T11:00:00", { kind: "video" })]);
    renderFolder();
    expect(await screen.findByRole("button", { name: "Abrir a.jpg, favorita" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Abrir c.mp4, vídeo" })).toBeTruthy();
  });

  it("deletes in two steps, moves to the next photo and brings the photo back with the Desfazer toast", async () => {
    const { fetch } = galleryApi();
    const { toast } = renderFolder();
    (await screen.findByRole("button", { name: "Abrir a.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "a.jpg" });
    (await within(viewer).findByRole("button", { name: "Excluir foto" })).click();
    expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false); // the first click only asks
    (await within(viewer).findByRole("button", { name: "Confirmar exclusão" })).click();
    expect(await screen.findByRole("dialog", { name: "rio.jpg" })).toBeTruthy(); // the next photo
    expect(fetch.mock.calls.find(([, init]) => init?.method === "DELETE")?.[0]).toBe("/api/assets/2");
    const [message, opts] = toast.mock.calls.find(([m]) => m === "Foto excluída")!;
    expect(message).toBe("Foto excluída");
    opts.action.run();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/assets/2/restore" && init?.method === "POST")).toBe(true));
  });

  it("closes the viewer when the photo deleted was the only one", async () => {
    galleryApi([item(2, "a.jpg", "2026-09-06T10:00:00")]);
    renderFolder();
    (await screen.findByRole("button", { name: "Abrir a.jpg" })).click();
    const viewer = await screen.findByRole("dialog", { name: "a.jpg" });
    (await within(viewer).findByRole("button", { name: "Excluir foto" })).click();
    (await within(viewer).findByRole("button", { name: "Confirmar exclusão" })).click();
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "a.jpg" })).toBeNull());
  });

  it("moves a folder: the sheet starts with the folder's own fields and sends the new path", async () => {
    const { fetch } = galleryApi();
    const { toast } = renderFolder();
    (await screen.findByRole("button", { name: "Mover ou renomear" })).click();
    const sheet = await screen.findByRole("dialog", { name: "Mover pasta" });
    const event = within(sheet).getByLabelText("Evento") as HTMLInputElement;
    expect(event.value).toBe("Serra Catarinense");
    expect(within(sheet).getByLabelText("Mês")).toBeTruthy();
    expect(within(sheet).queryByLabelText("Local")).toBeNull(); // an event has no place level
    fireEvent.change(event, { target: { value: "Serra Azul" } });
    within(sheet).getByRole("button", { name: "Mover" }).click();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/folders/2/move" && init?.method === "POST")).toBe(true));
    const post = fetch.mock.calls.find(([u]) => u === "/api/folders/2/move")!;
    expect(JSON.parse(post[1]!.body as string)).toEqual({ newPath: "2026/2026-09_Serra Azul" });
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Pasta movida"), { timeout: 3000 });
  });
});

describe("Folder tabs", () => {
  /** Answers the folder listing with `counts` on the first page; `seen` holds every listing URL asked for. */
  function tabsApi(counts: { edited: number; unedited: number }) {
    const seen: string[] = [];
    mockFetch((url) => {
      if (url === "/api/folders") return { body: tree };
      if (url.startsWith("/api/folders/2/assets")) {
        seen.push(url);
        return { body: { assets: [item(1, "rio.jpg", "2026-09-06T11:00:00")], next_cursor: null, counts } };
      }
      return { status: 404 };
    });
    return seen;
  }
  const renderTabs = (route = "/pasta/2") =>
    renderApp(<><Where /><Routes><Route path="/pasta/:id" element={<Folder />} /></Routes></>, undefined, route);

  it("opens on Editadas with the counts, and Não editadas goes to the URL and the request", async () => {
    const seen = tabsApi({ edited: 2, unedited: 3 });
    renderTabs();
    const tabs = await screen.findByRole("group", { name: "Mostrar" });
    expect(within(tabs).getAllByRole("button").map((b) => b.textContent)).toEqual(["Editadas 2", "Não editadas 3", "Todas 5"]);
    expect(within(tabs).getByRole("button", { name: "Editadas 2" }).getAttribute("aria-pressed")).toBe("true");
    expect(seen).toContain("/api/folders/2/assets?edited=1&cursor=");
    within(tabs).getByRole("button", { name: "Não editadas 3" }).click();
    await waitFor(() => expect(screen.getByLabelText("local").textContent).toBe("/pasta/2?aba=nao-editadas"));
    await waitFor(() => expect(seen).toContain("/api/folders/2/assets?edited=0&cursor="));
    expect(screen.getByRole("group", { name: "Mostrar" })).toBeTruthy();
  });

  it("lists Todas, with no tabs, when nothing is edited", async () => {
    const seen = tabsApi({ edited: 0, unedited: 3 });
    renderTabs();
    await waitFor(() => expect(seen).toContain("/api/folders/2/assets?cursor="));
    expect(screen.getByLabelText("local").textContent).toBe("/pasta/2");
    expect(screen.queryByRole("group", { name: "Mostrar" })).toBeNull();
  });

  it("shows no tabs when there is nothing unedited", async () => {
    tabsApi({ edited: 4, unedited: 0 });
    renderTabs();
    await screen.findByRole("button", { name: "Abrir rio.jpg" });
    expect(screen.queryByRole("group", { name: "Mostrar" })).toBeNull();
  });
});
