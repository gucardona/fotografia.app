import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import type { AssetItem } from "../../api/types";
import { mockFetch, renderApp } from "../../test/fixtures";
import { detail, item } from "../../test/gallery";
import { Viewer } from "./Viewer";

const assets = [
  item(1, "rio.jpg", "2026-09-06T11:00:00", { raw_id: 9, edited: false }),
  item(2, "a.jpg", "2026-09-06T12:00:00", { raw_id: null, edited: false }),
] as AssetItem[];

/** The viewer with the page's part of it: the open id, which "Próxima foto" changes. */
function Page() {
  const [open, setOpen] = useState(1);
  return <Viewer assets={assets} loaded id={open} onSelect={setOpen} onClose={() => {}} />;
}

function setup() {
  const fetch = mockFetch((url, init) => {
    if (init.method === "DELETE") return { status: 204 };
    if (url === "/api/assets/1") return { body: detail({ id: 1, name: "rio.jpg", raw_id: 9, edited: false }) };
    if (url === "/api/assets/9") return { body: detail({ id: 9, name: "rio.ARW", raw_id: null, edited: true, camera: "RAW CAM" }) };
    if (url === "/api/assets/2") return { body: detail({ id: 2, name: "a.jpg", raw_id: null, edited: false }) };
    return { status: 404 };
  });
  renderApp(<Page />);
  return fetch;
}

describe("Viewer Editada | RAW", () => {
  it("switches the photo and the panel to the RAW, and keeps no switch on an unpaired photo", async () => {
    setup();
    const dialog = await screen.findByRole("dialog", { name: "rio.jpg" });
    const mode = await within(dialog).findByRole("group", { name: "Versão" });
    for (const name of ["Editada", "RAW", "Comparar"]) expect(within(mode).getByRole("button", { name })).toBeTruthy();
    expect(within(mode).getByRole("button", { name: "Editada" }).getAttribute("aria-pressed")).toBe("true");
    expect(dialog.querySelector(".viewer-stage img")?.getAttribute("src")).toBe("/api/assets/1/thumb/large");

    fireEvent.click(within(mode).getByRole("button", { name: "RAW" }));
    await waitFor(() => expect(dialog.querySelector(".viewer-stage img")?.getAttribute("src")).toBe("/api/assets/9/thumb/large"));
    expect(await within(dialog).findByText("RAW CAM")).toBeTruthy();
    expect(within(dialog).getByRole("link", { name: "Baixar original" }).getAttribute("href")).toBe("/api/assets/9/download");

    fireEvent.click(within(dialog).getByRole("button", { name: "Próxima foto" }));
    await waitFor(() => expect(dialog.querySelector(".viewer-stage img")?.getAttribute("src")).toBe("/api/assets/2/thumb/large"));
    expect(within(dialog).queryByRole("group", { name: "Versão" })).toBeNull();
  });

  it("deleting the RAW from RAW mode goes back to the edit", async () => {
    const fetch = setup();
    const dialog = await screen.findByRole("dialog", { name: "rio.jpg" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "RAW" }));
    await within(dialog).findByText("RAW CAM");
    fireEvent.click(within(dialog).getByRole("button", { name: "Excluir foto" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirmar exclusão" }));
    await waitFor(() => expect(dialog.querySelector(".viewer-stage img")?.getAttribute("src")).toBe("/api/assets/1/thumb/large"));
    expect(fetch.mock.calls.some(([u, i]) => u === "/api/assets/9" && i?.method === "DELETE")).toBe(true);
    expect(within(dialog).getByRole("button", { name: "Editada" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("Comparar shows both versions, and the arrows on its line move the line, not the photo", async () => {
    setup();
    const dialog = await screen.findByRole("dialog", { name: "rio.jpg" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "Comparar" }));
    expect(within(dialog).getByRole("img", { name: "rio.jpg (RAW)" }).getAttribute("src")).toBe("/api/assets/9/thumb/large");
    fireEvent.keyDown(within(dialog).getByRole("slider", { name: "Posição da comparação" }), { key: "ArrowRight" });
    expect(screen.getByRole("dialog", { name: "rio.jpg" })).toBeTruthy();
    fireEvent.keyDown(document.body, { key: "ArrowRight" });
    await screen.findByRole("dialog", { name: "a.jpg" });
  });

  it("a favorite set on the edit shows on the RAW at once", async () => {
    let fav = false;
    mockFetch((url, init) => {
      if (init.method === "PATCH") fav = JSON.parse(init.body as string).favorite;
      if (url === "/api/assets/1") return { body: detail({ id: 1, name: "rio.jpg", raw_id: 9, edited: false, favorite: fav }) };
      if (url === "/api/assets/9") return { body: detail({ id: 9, name: "rio.ARW", raw_id: null, edited: true, camera: "RAW CAM", favorite: fav }) };
      return { status: 404 };
    });
    renderApp(<Page />);
    const dialog = await screen.findByRole("dialog", { name: "rio.jpg" });
    const mode = await within(dialog).findByRole("group", { name: "Versão" });
    fireEvent.click(within(mode).getByRole("button", { name: "RAW" }));
    await within(dialog).findByText("RAW CAM");
    fireEvent.click(within(mode).getByRole("button", { name: "Editada" }));
    await waitFor(() => expect(within(dialog).queryByText("RAW CAM")).toBeNull());
    fireEvent.click(within(dialog).getByRole("button", { name: "Favorita" }));
    await waitFor(() => expect(within(dialog).getByRole("button", { name: "Favorita" }).getAttribute("aria-pressed")).toBe("true"));
    fireEvent.click(within(mode).getByRole("button", { name: "RAW" }));
    expect(within(dialog).getByText("RAW CAM")).toBeTruthy();
    expect(within(dialog).getByRole("button", { name: "Favorita" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("names the RAW while its detail loads", async () => {
    mockFetch((url) => {
      if (url === "/api/assets/1") return { body: detail({ id: 1, name: "rio.jpg", raw_id: 9, edited: false }) };
      return { status: 404 }; // the RAW's detail never arrives
    });
    renderApp(<Page />);
    const dialog = await screen.findByRole("dialog", { name: "rio.jpg" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "RAW" }));
    expect(dialog.querySelector(".viewer-stage img")?.getAttribute("alt")).toBe("rio.jpg (RAW)");
  });
});
