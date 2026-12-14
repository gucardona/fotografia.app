import { expect, test, type Page } from "@playwright/test";
import { email, password } from "./global-setup";

// Login is rate limited per IP (10 per 15 minutes) and every test signs in, so each browser context
// gets its own address; the server trusts X-Forwarded-For from loopback.
const fakeIP = () => ({ "X-Forwarded-For": `10.${Math.floor(Math.random() * 250)}.${Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}` });
test.beforeEach(async ({ context }) => context.setExtraHTTPHeaders(fakeIP()));

async function signIn(page: Page) {
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // without a session, it lands on the login
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByRole("heading", { name: "Galeria" })).toBeVisible();
}

test("a wrong password shows the message and stays on the login", async ({ page }) => {
  await page.goto("/login");
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha", { exact: true }).fill("errada-errada");
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("E-mail ou senha incorretos")).toBeVisible();
  await expect(page).toHaveURL(/\/login$/);
});

test("signs in to an empty Galeria with the four destinations, and signs out through Ajustes", async ({ page }) => {
  await signIn(page);
  await expect(page.getByText("Nenhuma foto ainda.")).toBeVisible();
  for (const name of ["Galeria", "Álbuns", "Links", "Lixeira"]) {
    await expect(page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true }).getByRole("link", { name })).toBeVisible();
  }

  await page.getByRole("link", { name: "Ajustes" }).filter({ visible: true }).click();
  await expect(page.getByText(`Ana Souza · ${email}`)).toBeVisible();
  await page.getByRole("button", { name: "Sair" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // the session is gone
});

test("moves between the destinations", async ({ page }) => {
  await signIn(page);
  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Álbuns" }).click();
  await expect(page).toHaveURL(/\/albuns$/);
  await expect(page.getByRole("heading", { name: "Álbuns" })).toBeVisible();
  await nav.getByRole("link", { name: "Galeria" }).click();
  await expect(page.getByRole("heading", { name: "Galeria" })).toBeVisible();
});

test("/healthz answers ok", async ({ request }) => {
  const res = await request.get("/healthz");
  expect(res.status()).toBe(200);
  expect(await res.text()).toBe("ok");
});
