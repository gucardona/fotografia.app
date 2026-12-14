import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { describe, expect, it, vi } from "vitest";
import { bodyOf, mockFetch } from "../test/fixtures";
import { Login } from "./Login";

function renderLogin() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/login"]}>
        <Routes>
          <Route path="/login" element={<Login />} />
          <Route path="/" element={<p>Galeria</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return userEvent.setup();
}

describe("Login", () => {
  it("signs in and goes to the gallery", async () => {
    const fetch = mockFetch({ body: { id: 1 } });
    const user = renderLogin();
    await user.type(screen.getByLabelText("E-mail"), "ana@example.com");
    await user.type(screen.getByLabelText("Senha"), "senha-segura");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    expect(await screen.findByText("Galeria")).toBeTruthy();
    expect(fetch.mock.calls[0][0]).toBe("/api/auth/login");
    expect(bodyOf(fetch)).toEqual({ email: "ana@example.com", password: "senha-segura" });
  });

  it("offers no sign-up", () => {
    renderLogin();
    expect(screen.queryByRole("button", { name: /criar/i })).toBeNull();
    expect(screen.queryByLabelText("Repita a senha")).toBeNull();
  });

  it("shows the message when the password is wrong", async () => {
    mockFetch({ status: 401, body: { error: { code: "unauthenticated", message: "E-mail ou senha incorretos" } } });
    const user = renderLogin();
    await user.type(screen.getByLabelText("E-mail"), "ana@example.com");
    await user.type(screen.getByLabelText("Senha"), "errada!!");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    expect(await screen.findByText("E-mail ou senha incorretos")).toBeTruthy();
    expect(screen.queryByText("Galeria")).toBeNull();
  });

  it("tells when there is no connection", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new TypeError("offline"))));
    const user = renderLogin();
    await user.type(screen.getByLabelText("E-mail"), "ana@example.com");
    await user.type(screen.getByLabelText("Senha"), "x");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    expect(await screen.findByText("Sem conexão. Tente de novo.")).toBeTruthy();
  });

  it("fields are an email and a current password, for password managers", () => {
    renderLogin();
    const email = screen.getByLabelText("E-mail") as HTMLInputElement;
    const password = screen.getByLabelText("Senha") as HTMLInputElement;
    expect([email.type, email.autocomplete]).toEqual(["email", "email"]);
    expect([password.type, password.autocomplete]).toEqual(["password", "current-password"]);
  });

  it("a field error sits under its own field", async () => {
    mockFetch({ status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { email: "e-mail inválido" } } } });
    const user = renderLogin();
    await user.type(screen.getByLabelText("E-mail"), "x@y");
    await user.type(screen.getByLabelText("Senha"), "123");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    const message = await screen.findByText("e-mail inválido");
    expect(message.previousElementSibling?.contains(screen.getByLabelText("E-mail"))).toBe(true);
  });

  it("the button is off while the request is on its way", async () => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
    const user = renderLogin();
    await user.type(screen.getByLabelText("E-mail"), "ana@example.com");
    await user.type(screen.getByLabelText("Senha"), "senha-segura");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    await waitFor(() => expect((screen.getByRole("button", { name: "Entrar" }) as HTMLButtonElement).disabled).toBe(true));
  });
});
