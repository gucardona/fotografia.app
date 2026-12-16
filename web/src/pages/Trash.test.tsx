import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { mockFetch, renderApp } from "../test/fixtures";
import { item } from "../test/gallery";
import { Trash } from "./Trash";

const trashed = (id: number, name: string, days: number) => ({ ...item(id, name, null), days_left: days });

function trashApi(assets: ReturnType<typeof trashed>[]) {
  const fetch = mockFetch((url, init) => {
    if (url === "/api/me") return { body: { user: { id: 1, name: "Admin" } } };
    if (url.startsWith("/api/trash?")) return { body: { assets, next_cursor: null } };
    if (/^\/api\/assets\/\d+\/restore$/.test(url) && init.method === "POST") return { status: 204 };
    if (/^\/api\/trash\/\d+$/.test(url) && init.method === "DELETE") return { status: 204 };
    return { status: 404 };
  });
  return fetch;
}

describe("Trash", () => {
  it("lists what was deleted with its thumbnail from the trash route and the days left", async () => {
    trashApi([trashed(4, "um.jpg", 30), trashed(5, "dois.jpg", 1), trashed(6, "tres.jpg", 0)]);
    renderApp(<Trash />);
    const list = await screen.findByRole("list", { name: "Fotos na lixeira" });
    expect(within(list).getByRole("img", { name: "um.jpg" }).getAttribute("src")).toBe("/api/assets/4/thumb/small?trash=1");
    expect(within(list).getByText("Restam 30 dias")).toBeTruthy();
    expect(within(list).getByText("Resta 1 dia")).toBeTruthy();
    expect(within(list).getByText("Sai hoje")).toBeTruthy();
  });

  it("says the trash is empty", async () => {
    trashApi([]);
    renderApp(<Trash />);
    expect(await screen.findByText(/A Lixeira está vazia/)).toBeTruthy();
  });

  it("restores a photo", async () => {
    const fetch = trashApi([trashed(4, "um.jpg", 30)]);
    const { toast } = renderApp(<Trash />);
    (await screen.findByRole("button", { name: "Restaurar um.jpg" })).click();
    await waitFor(() => expect(toast).toHaveBeenCalledWith("um.jpg restaurada"));
    expect(fetch.mock.calls.some(([u, init]) => u === "/api/assets/4/restore" && init?.method === "POST")).toBe(true);
  });

  it("deletes for good only after the second step", async () => {
    const fetch = trashApi([trashed(4, "um.jpg", 30)]);
    renderApp(<Trash />);
    (await screen.findByRole("button", { name: "Excluir um.jpg agora" })).click();
    expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
    (await screen.findByRole("button", { name: "Confirmar exclusão de um.jpg" })).click();
    await waitFor(() => expect(fetch.mock.calls.some(([u, init]) => u === "/api/trash/4" && init?.method === "DELETE")).toBe(true));
  });
});
