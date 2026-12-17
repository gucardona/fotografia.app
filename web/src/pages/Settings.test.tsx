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
    expect(await shows(reading)).toBe("Lendo arquivos: 1.234 de 2.938 · 27,6 de 65,8 GB (42%) · faltam cerca de 3 min");
  });

  it("takes the reading percentage from the bytes, not the objects", async () => {
    const p = { ...reading, objects_done: 4, objects_total: 1923, bytes_done: 0.7e9, bytes_total: 38.3e9 };
    expect(await shows(p)).toContain("Lendo arquivos: 4 de 1.923 · 0,7 de 38,3 GB (2%)");
  });

  it("falls back to the objects when there are no bytes to read", async () => {
    expect(await shows({ ...reading, objects_done: 1, objects_total: 4, bytes_done: 0, bytes_total: 0 })).toContain("(25%)");
  });

  it("adds the thumbnails made so far under the reading line", async () => {
    const text = await shows({ ...reading, thumbs_done: 120, thumbs_total: 500 });
    expect(screen.getByText(/^Lendo arquivos:/)).toBeTruthy();
    expect(screen.getByText("Miniaturas: 120 prontas")).toBeTruthy();
    expect(text).not.toContain("500");
  });

  it("shows no thumbnails line while reading until one is made", async () => {
    expect(await shows(reading)).not.toContain("Miniaturas");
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

  describe("automatic index", () => {
    const sched = { mode: "daily", hour: 3, last_run: null as string | null };
    const setup = (auto = sched) =>
      mockFetch((url, init) => {
        if (url === "/api/settings/status") return { body: status };
        if (url === "/api/index") return { body: idle };
        if (url === "/api/settings/auto-index" && init.method === "PUT") return { body: JSON.parse(init.body as string) };
        if (url === "/api/settings/auto-index") return { body: auto };
        return { status: 404 };
      });

    it("shows the saved mode and the hour only for once a day", async () => {
      setup();
      renderApp(<Settings />);
      expect(((await screen.findByLabelText("Indexação automática")) as HTMLSelectElement).value).toBe("daily");
      expect(((await screen.findByLabelText("às")) as HTMLSelectElement).value).toBe("3");
      expect(screen.getByRole("option", { name: "03:00" })).toBeTruthy();
      cleanup();
      setup({ ...sched, mode: "hourly" });
      renderApp(<Settings />);
      expect(((await screen.findByLabelText("Indexação automática")) as HTMLSelectElement).value).toBe("hourly");
      expect(screen.queryByLabelText("às")).toBeNull();
    });

    it("saves on change and says so", async () => {
      const fetch = setup();
      const { toast } = renderApp(<Settings />);
      await userEvent.selectOptions(await screen.findByLabelText("Indexação automática"), "every6h");
      await waitFor(() => expect(toast).toHaveBeenCalledWith("Ajuste salvo"));
      const puts = () => fetch.mock.calls.filter(([, init]) => init?.method === "PUT").map(([, init]) => JSON.parse(String(init?.body)));
      expect(puts()).toEqual([{ mode: "every6h", hour: 3 }]);
      await userEvent.selectOptions(await screen.findByLabelText("Indexação automática"), "daily");
      await userEvent.selectOptions(await screen.findByLabelText("às"), "22");
      await waitFor(() => expect(puts().at(-1)).toEqual({ mode: "daily", hour: 22 }));
    });

    it("shows the server's message when saving fails", async () => {
      mockFetch((url, init) => {
        if (url === "/api/settings/status") return { body: status };
        if (url === "/api/index") return { body: idle };
        if (init.method === "PUT") return { status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { mode: "Escolha uma das opções de indexação" } } } };
        return { body: sched };
      });
      const { toast } = renderApp(<Settings />);
      await userEvent.selectOptions(await screen.findByLabelText("Indexação automática"), "off");
      await waitFor(() => expect(toast).toHaveBeenCalledWith("Escolha uma das opções de indexação"));
    });

    it("says when it last ran, or that it has not", async () => {
      setup();
      renderApp(<Settings />);
      expect(await screen.findByText("Ainda não rodou")).toBeTruthy();
      cleanup();
      setup({ ...sched, last_run: new Date(2026, 11, 17, 3, 4).toISOString() });
      renderApp(<Settings />);
      expect(await screen.findByText("Última indexação automática: 17 de dezembro, 03:04")).toBeTruthy();
    });
  });
});
