import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { ShareSheet } from "./ShareSheet";

describe("ShareSheet", () => {
  it("creates a link with the chosen options, shows the address once and offers to copy it", async () => {
    const fetch = mockFetch({ status: 201, body: { share: { id: 1 }, path: "/s/tok-abc" } });
    const writeText = vi.fn(async () => {});
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const { toast } = renderApp(<ShareSheet open onClose={() => {}} target={{ type: "folder", id: 3 }} />);

    await userEvent.type(screen.getByLabelText("Senha"), "segredo-123");
    await userEvent.click(screen.getByRole("button", { name: "Original", pressed: false }));
    await userEvent.click(screen.getByRole("button", { name: "7 dias" }));
    await userEvent.click(screen.getByRole("button", { name: "Criar link" }));

    const link = await screen.findByLabelText("Link");
    expect((link as HTMLInputElement).value).toBe(`${location.origin}/s/tok-abc`);
    expect(screen.getByText("Copie agora, o link não aparece de novo.")).toBeTruthy();
    const body = bodyOf(fetch);
    expect(body).toMatchObject({ target_type: "folder", target_id: 3, password: "segredo-123", can_download: "original", strip_gps: true });
    expect(Date.parse(body.expires_at) - Date.now()).toBeGreaterThan(6.9 * 86_400_000);

    await userEvent.click(screen.getByRole("button", { name: "Copiar link" }));
    expect(writeText).toHaveBeenCalledWith(`${location.origin}/s/tok-abc`);
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Link copiado"));
  });

  it("starts safe: view only, no end date, positions removed, and shows the server's refusal", async () => {
    const fetch = mockFetch({ status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { password: "A senha deve ter de 6 caracteres a 72 bytes" } } } });
    renderApp(<ShareSheet open onClose={() => {}} target={{ type: "album", id: 2 }} />);
    expect(screen.getByRole("switch", { name: "Remover a localização dos downloads" }).getAttribute("aria-checked")).toBe("true");
    await userEvent.click(screen.getByRole("button", { name: "Criar link" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(bodyOf(fetch)).toMatchObject({ target_type: "album", password: "", can_download: "none", expires_at: "" });
  });
});
