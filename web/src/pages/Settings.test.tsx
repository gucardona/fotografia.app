import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { mockFetch, renderApp } from "../test/fixtures";
import { Settings } from "./Settings";

const status = { bucket: true, folders: 3, assets: 120, trashed: 4, open_uploads: 1 };

describe("Settings", () => {
  it("shows the bucket status and the library counts", async () => {
    mockFetch((url) => (url === "/api/settings/status" ? { body: status } : { status: 404 }));
    renderApp(<Settings />);
    expect(await screen.findByText("Armazenamento configurado")).toBeTruthy();
    const counts = screen.getByRole("list", { name: "Biblioteca" });
    expect(within(counts).getByText("120")).toBeTruthy();
    expect(within(counts).getByText("4")).toBeTruthy();
  });

  it("says the bucket is not configured, and points to the setup doc", async () => {
    mockFetch((url) => (url === "/api/settings/status" ? { body: { ...status, bucket: false } } : { status: 404 }));
    renderApp(<Settings />);
    expect(await screen.findByText("Armazenamento não configurado")).toBeTruthy();
    expect(screen.getByText(/docs\/ops\/b2-setup\.md/)).toBeTruthy();
  });

  const idle = { phase: "idle", phase_seconds: 0, objects_done: 0, objects_total: 0, bytes_done: 0, bytes_total: 0, thumbs_done: 0, thumbs_total: 0 };
  const reading = { ...idle, phase: "reading", phase_seconds: 120, objects_done: 1234, objects_total: 2938, bytes_done: 27.6e9, bytes_total: 65.8e9 };
  const shows = async (body: object) => {
    mockFetch((url) => (url === "/api/settings/status" ? { body: status } : url === "/api/index" ? { body } : { status: 404 }));
    renderApp(<Settings />);
    return (await screen.findByRole("status")).textContent ?? "";
  };

  it("starts the index and shows what changed when it is done", async () => {
    const fetch = mockFetch((url, init) => {
      if (url === "/api/settings/status") return { status: 200, body: status };
      if (url === "/api/index" && init.method === "POST") return { status: 202, body: { ...idle, phase: "listing" } };
      if (url === "/api/index") return { body: { ...idle, phase: "done", result: { added: 5, changed: 1, hidden: 0, moved: 2, duplicates: 3, failed: 0 } } };
      return { status: 404 };
    });
    renderApp(<Settings />);
    await userEvent.click(await screen.findByRole("button", { name: "Indexar agora" }));
    const res = await screen.findByRole("status");
    await waitFor(() => expect(res.textContent).toContain("5 novos"), { timeout: 4000 });
    expect(res.textContent).toContain("1 alterado");
    expect(res.textContent).toContain("2 movidos");
    expect(res.textContent).toContain("3 duplicados");
    await waitFor(() => expect(fetch.mock.calls.filter(([u]) => u === "/api/settings/status").length).toBeGreaterThan(1)); // counts refreshed
  });

  it("says it is listing the storage", async () => {
    expect(await shows({ ...idle, phase: "listing" })).toBe("Listando o armazenamento…");
  });

  it("shows the reading progress with the estimate", async () => {
    // 120 s for 27.6 of 65.8 GB: the other 38.2 GB take about 166 s, 3 min
    expect(await shows(reading)).toBe("Lendo arquivos: 1.234 de 2.938 (42%) · 27,6 de 65,8 GB · faltam cerca de 3 min");
  });

  it("shows the thumbnails progress, hours included", async () => {
    const p = { ...idle, phase: "thumbnails", phase_seconds: 600, thumbs_done: 800, thumbs_total: 2938 };
    expect(await shows(p)).toBe("Miniaturas: 800 de 2.938 (27%) · faltam cerca de 27 min");
    cleanup();
    expect(await shows({ ...p, thumbs_done: 100 })).toContain("faltam cerca de 4 h 44 min");
  });

  it("hides the estimate before 10 s of the phase or 1% done", async () => {
    expect(await shows({ ...reading, phase_seconds: 9 })).toContain("calculando o tempo…");
    cleanup();
    expect(await shows({ ...reading, bytes_done: 0.5e9 })).toContain("calculando o tempo…");
  });

  it("shows the error of a failed run", async () => {
    expect(await shows({ ...idle, phase: "failed", error: "A indexação falhou." })).toBe("A indexação falhou.");
  });

  it("disables the button while a run is active", async () => {
    await shows(reading);
    expect((screen.getByRole("button", { name: "Indexando…" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("polls while a run is active and stops at done", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const count = (f: ReturnType<typeof mockFetch>) => f.mock.calls.filter(([u]) => u === "/api/index").length;
      let f = mockFetch((url) => (url === "/api/settings/status" ? { body: status } : { body: reading }));
      renderApp(<Settings />);
      await screen.findByRole("status");
      await vi.advanceTimersByTimeAsync(5000);
      expect(count(f)).toBeGreaterThan(1);
      cleanup();
      f = mockFetch((url) => (url === "/api/settings/status" ? { body: status } : { body: { ...idle, phase: "done" } }));
      renderApp(<Settings />);
      await screen.findByRole("status");
      await vi.advanceTimersByTimeAsync(5000);
      expect(count(f)).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("shows the server's message when the index fails", async () => {
    mockFetch((url, init) => (url === "/api/settings/status" ? { body: status } : url === "/api/index" && init.method !== "POST" ? { body: idle } : { status: 409, body: { error: { code: "conflict", message: "Há uma pasta sendo movida." } } }));
    renderApp(<Settings />);
    await userEvent.click(await screen.findByRole("button", { name: "Indexar agora" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Há uma pasta sendo movida.");
  });
});
