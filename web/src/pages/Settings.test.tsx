import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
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

  it("indexes now and shows what changed", async () => {
    const fetch = mockFetch((url, init) => {
      if (url === "/api/settings/status") return { body: status };
      if (url === "/api/index" && init.method === "POST") return { body: { added: 5, changed: 1, hidden: 0, moved: 2, duplicates: 3, failed: 0 } };
      return { status: 404 };
    });
    renderApp(<Settings />);
    await userEvent.click(await screen.findByRole("button", { name: "Indexar agora" }));
    const res = await screen.findByRole("status"); // mounted empty, filled when the result arrives
    await waitFor(() => expect(res.textContent).toContain("5 novos"));
    expect(res.textContent).toContain("5 novos");
    expect(res.textContent).toContain("1 alterado");
    expect(res.textContent).toContain("2 movidos");
    expect(res.textContent).toContain("3 duplicados");
    await waitFor(() => expect(fetch.mock.calls.filter(([u]) => u === "/api/settings/status").length).toBeGreaterThan(1)); // counts refreshed
  });

  it("shows the server's message when the index fails", async () => {
    mockFetch((url) => (url === "/api/settings/status" ? { body: status } : { status: 409, body: { error: { code: "conflict", message: "Há uma pasta sendo movida." } } }));
    renderApp(<Settings />);
    await userEvent.click(await screen.findByRole("button", { name: "Indexar agora" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Há uma pasta sendo movida.");
  });
});
