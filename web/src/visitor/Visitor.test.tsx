import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { bodyOf, mockFetch } from "../test/fixtures";
import { Visitor } from "./Visitor";

const asset = (id: number, name: string, over = {}) => ({ id, name, kind: "photo", width: 600, height: 400, taken_at: "2026-09-06", download: true, ...over });
const meta = (over = {}) => ({ title: "2026-09-06_Rio-do-Rastro", kind: "folder", can_download: "jpeg", zip: true, assets: [asset(1, "a.jpg"), asset(2, "b.jpg", { taken_at: "2026-09-07" })], ...over });

describe("Visitor", () => {
  it("shows the grid by day with thumbnails from the share's own routes, and no admin chrome", async () => {
    mockFetch({ body: meta() });
    render(<Visitor token="tok" />);
    expect(await screen.findByRole("heading", { name: "Rio do Rastro" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "6 de setembro de 2026" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "7 de setembro de 2026" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "a.jpg" }).getAttribute("src")).toBe("/api/s/tok/assets/1/thumb/small");
    expect(screen.getByRole("link", { name: "Baixar tudo (ZIP)" }).getAttribute("href")).toBe("/api/s/tok/zip");
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.queryByRole("link", { name: /Ajustes|Galeria|Links/ })).toBeNull();
  });

  it("opens a photo full screen with the download its mode allows, and not for a file it does not give", async () => {
    mockFetch({ body: meta({ assets: [asset(1, "a.jpg"), asset(2, "x.arw", { download: false })], can_download: "original" }) });
    render(<Visitor token="tok" />);
    await userEvent.click(await screen.findByRole("button", { name: "Abrir a.jpg" }));
    const dlg = screen.getByRole("dialog", { name: "a.jpg" });
    expect(dlg.querySelector("img")?.getAttribute("src")).toBe("/api/s/tok/assets/1/thumb/large");
    expect(screen.getByRole("link", { name: "Baixar original" }).getAttribute("href")).toBe("/api/s/tok/assets/1/download");
    await userEvent.click(screen.getByRole("button", { name: "Próxima foto" }));
    expect(screen.getByRole("dialog", { name: "x.arw" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: /Baixar original/ })).toBeNull();
    expect(screen.getByText("O ZIP leva só os arquivos que este link deixa baixar.")).toBeTruthy();
  });

  it("puts the photo in full screen from the visitor's viewer too, when the browser has the API", async () => {
    Object.defineProperty(document, "fullscreenEnabled", { value: true, configurable: true });
    Object.defineProperty(HTMLElement.prototype, "requestFullscreen", { value: () => Promise.resolve(), configurable: true, writable: true });
    try {
      mockFetch({ body: meta({ assets: [asset(1, "a.jpg"), asset(2, "v.mp4", { kind: "video" })] }) });
      render(<Visitor token="tok" />);
      await userEvent.click(await screen.findByRole("button", { name: "Abrir a.jpg" }));
      expect(screen.getByRole("button", { name: "Tela cheia", pressed: false })).toBeTruthy();
      const asked = vi.spyOn(HTMLElement.prototype, "requestFullscreen");
      await userEvent.click(within(screen.getByRole("dialog", { name: "a.jpg" })).getByRole("img", { name: "a.jpg" })); // a click on the photo asks too
      expect(asked).toHaveBeenCalledOnce();
      await userEvent.click(screen.getByRole("button", { name: "Próxima foto" }));
      expect(screen.queryByRole("button", { name: /tela cheia/i })).toBeNull();
    } finally {
      delete (document as unknown as Record<string, unknown>).fullscreenEnabled;
      delete (HTMLElement.prototype as unknown as Record<string, unknown>).requestFullscreen;
    }
  });

  it("a view-only link has no download and no ZIP", async () => {
    mockFetch({ body: meta({ can_download: "none", zip: false, assets: [asset(1, "a.jpg", { download: false })] }) });
    render(<Visitor token="tok" />);
    await userEvent.click(await screen.findByRole("button", { name: "Abrir a.jpg" }));
    expect(screen.queryByRole("link", { name: /Baixar/ })).toBeNull();
  });

  it("asks for the password, says the same thing for every refusal, and opens the album once it is right", async () => {
    let unlocked = false;
    const fetch = mockFetch((url, init) => {
      if (url === "/api/s/tok/unlock") {
        const ok = JSON.parse(init.body as string).password === "certa-certa";
        unlocked ||= ok;
        return ok ? { status: 204 } : { status: 401, body: { error: { code: "unlock_failed", message: "Não foi possível abrir o link com esta senha" } } };
      }
      return unlocked ? { body: meta() } : { status: 401, body: { error: { code: "password_required", message: "Este link é protegido por senha" } } };
    });
    render(<Visitor token="tok" />);
    expect(await screen.findByRole("heading", { name: "Este link é protegido por senha" })).toBeTruthy();
    await userEvent.type(screen.getByLabelText("Senha"), "errada-errada");
    await userEvent.click(screen.getByRole("button", { name: "Abrir" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Não foi possível abrir o link com esta senha");
    await userEvent.clear(screen.getByLabelText("Senha"));
    await userEvent.type(screen.getByLabelText("Senha"), "certa-certa");
    await userEvent.click(screen.getByRole("button", { name: "Abrir" }));
    expect(await screen.findByRole("heading", { name: "Rio do Rastro" })).toBeTruthy();
    expect(bodyOf(fetch, 1)).toEqual({ password: "errada-errada" });
  });

  it("an unavailable link says so and nothing else", async () => {
    mockFetch({ status: 404, body: { error: { code: "not_found", message: "Este link não está disponível" } } });
    render(<Visitor token="tok" />);
    expect(await screen.findByRole("heading", { name: "Este link não está disponível" })).toBeTruthy();
    await waitFor(() => expect(screen.queryByRole("img")).toBeNull());
  });
});
