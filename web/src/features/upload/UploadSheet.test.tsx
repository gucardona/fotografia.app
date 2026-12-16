import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "../../test/fixtures";
import { UploadSheet } from "./UploadSheet";

afterEach(() => vi.unstubAllGlobals());

describe("UploadSheet", () => {
  it("lists the open uploads and discards one", async () => {
    const calls: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      calls.push(`${init.method ?? "GET"} ${url}`);
      if (init.method === "DELETE") return new Response(null, { status: 204 });
      return new Response(JSON.stringify([{ id: 4, key: "2026/2026-09_Serra/2026-09-06_Rio/01-Originals/clip.mov", name: "clip.mov", size: 25e6, sha256: "s", part_size: 10, created_at: "t" }]));
    }));
    renderApp(<UploadSheet open onClose={() => {}} />);
    expect(await screen.findByText(/Escolha o mesmo arquivo/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Descartar clip.mov" }));
    await waitFor(() => expect(calls).toContain("DELETE /api/uploads/4"));
  });

  it("suggests the date from the file, keeps Enviar off until there is an event, and sends the form to the server", async () => {
    const posts: unknown[] = [];
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit = {}) => {
      if (init.method === "POST") posts.push(JSON.parse(init.body as string));
      return new Response(JSON.stringify(init.method === "POST" ? { status: "exists", id: 1 } : []));
    }));
    renderApp(<UploadSheet open onClose={() => {}} />);
    const file = new File([new Uint8Array(10)], "a.jpg", { lastModified: new Date(2024, 4, 17, 12).getTime() });
    await userEvent.upload(screen.getByLabelText("Arquivos"), file);
    await waitFor(() => expect((screen.getByLabelText("Data") as HTMLInputElement).value).toBe("2024-05-17"));
    const send = screen.getByRole("button", { name: "Enviar" });
    expect((send as HTMLButtonElement).disabled).toBe(true);
    await userEvent.type(screen.getByLabelText("Evento"), "Serra Catarinense");
    await userEvent.type(screen.getByLabelText("Local"), "Rio do Rastro");
    await userEvent.click(send);
    expect(await screen.findByText("Já existe")).toBeTruthy();
    expect(posts[0]).toMatchObject({ name: "a.jpg", size: 10, folder: { year: "2024", event: "2024-05_Serra Catarinense", day: "2024-05-17", place: "Rio do Rastro", sub: "02-Exports" } });
  });

  it("shows the server's message when a file is refused, and offers to try again", async () => {
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit = {}) =>
      init.method === "POST"
        ? new Response(JSON.stringify({ error: { code: "validation", message: "Dados inválidos", fields: { name: "Tipo de arquivo não aceito" } } }), { status: 400 })
        : new Response("[]")));
    renderApp(<UploadSheet open onClose={() => {}} />);
    await userEvent.upload(screen.getByLabelText("Arquivos"), new File(["x"], "a.jpg"));
    await userEvent.type(screen.getByLabelText("Evento"), "Serra");
    await userEvent.click(screen.getByRole("button", { name: "Enviar" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Tipo de arquivo não aceito");
    expect(screen.getByRole("button", { name: "Tentar de novo a.jpg" })).toBeTruthy();
  });

  it("lets a preset go without an event, and says where it goes", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("[]")));
    renderApp(<UploadSheet open onClose={() => {}} />);
    await userEvent.upload(screen.getByLabelText("Arquivos"), new File(["x"], "look.xmp"));
    expect(screen.getByText(/vão para a pasta _presets/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Enviar" }) as HTMLButtonElement).disabled).toBe(false);
  });
});
