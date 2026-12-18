import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";
import { password } from "./global-setup";

const shots = process.env.E2E_SHOTS ?? "test-results/shots"; // the delete and trash screenshots
const tag = (page: Page) => (page.viewportSize()?.width ?? 0) < 600 ? "phone" : "desktop";

// Login is rate limited per IP (10 per 15 minutes) and every test signs in, so each browser context
// gets its own address; the server trusts X-Forwarded-For from loopback.
const fakeIP = () => ({ "X-Forwarded-For": `10.${Math.floor(Math.random() * 250)}.${Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}` });
test.beforeEach(async ({ context }) => context.setExtraHTTPHeaders(fakeIP()));

async function signIn(page: Page) {
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // without a session, it lands on the login
  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByRole("heading", { name: "Galeria" })).toBeVisible();
}

test("a wrong password shows the message and stays on the login", async ({ page }) => {
  await page.goto("/login");
  await page.getByLabel("Senha", { exact: true }).fill("errada-errada");
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("Senha incorreta")).toBeVisible();
  await expect(page).toHaveURL(/\/login$/);
});

test("signs in to the Galeria with the five destinations, and signs out through Ajustes", async ({ page }) => {
  await signIn(page);
  for (const name of ["Galeria", "Fotos", "Álbuns", "Links", "Lixeira"]) {
    await expect(page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true }).getByRole("link", { name })).toBeVisible();
  }

  await page.getByRole("link", { name: "Ajustes" }).filter({ visible: true }).click();
  await expect(page.getByRole("heading", { name: "Ajustes" })).toBeVisible();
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

test("a photo taller than the window fits in the viewer", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 300 }); // shorter than the 480 px fixture
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const photo = page.getByRole("dialog", { name: "rio-02.jpg" }).getByRole("img", { name: "rio-02.jpg" });
  await expect(photo).toBeVisible();
  await expect.poll(async () => (await photo.boundingBox())?.height ?? 0).toBeGreaterThan(0);
  expect((await photo.boundingBox())?.height).toBeLessThanOrEqual(300);
});

test("an edited photo shows once with RAW, switches to its RAW, and the RAW is marked in 1-Originals", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  const tile = page.getByRole("button", { name: /^Abrir rio-03/ });
  await expect(tile).toHaveCount(1);
  await expect(tile.getByText("RAW")).toBeVisible();
  await tile.click();
  const viewer = page.getByRole("dialog", { name: "rio-03.jpg" });
  const mode = viewer.getByRole("group", { name: "Versão" });
  await expect(mode.getByRole("button", { name: "Editada", pressed: true })).toBeVisible();
  await mode.getByRole("button", { name: "RAW" }).click();
  await expect(viewer.getByRole("img", { name: "rio-03.ARW" })).toHaveAttribute("src", "/api/assets/4/thumb/large");
  await expect(viewer.getByRole("link", { name: "Baixar original" })).toHaveAttribute("href", "/api/assets/4/download");
  await viewer.getByRole("button", { name: "Próxima foto" }).click();
  await expect(page.getByRole("dialog", { name: "rio-01.jpg" }).getByRole("group", { name: "Versão" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page).not.toHaveURL(/foto=/); // closing goes Back: let it land before the next page

  await page.goto("/pasta/4");
  const raw = page.getByRole("button", { name: "Abrir rio-03.ARW, editada" });
  await expect(raw.getByText("Editada")).toBeVisible();
});

test("an event opens on Editadas, and Não editadas lists the RAW nobody edited", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  const tabs = page.getByRole("group", { name: "Mostrar" });
  await expect(tabs.getByRole("button", { name: /^Editadas/, pressed: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Abrir rio-04/ })).toHaveCount(0);
  await tabs.getByRole("button", { name: /^Não editadas/ }).click();
  await expect(page).toHaveURL(/aba=nao-editadas/);
  await expect(page.getByRole("button", { name: "Abrir rio-04.ARW" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toHaveCount(0);
});

test("compares the edit with its RAW by dragging the line, and a click on the photo stays out of full screen", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: /^Abrir rio-03/ }).click();
  const viewer = page.getByRole("dialog", { name: "rio-03.jpg" });
  await viewer.getByRole("group", { name: "Versão" }).getByRole("button", { name: "Comparar" }).click();
  const range = viewer.getByRole("slider", { name: "Posição da comparação" });
  await expect(range).toHaveValue("50");
  const box = await viewer.locator(".viewer-stage").boundingBox();
  if (!box) throw new Error("no stage");
  const y = box.y + box.height * 0.75; // under the switch, clear of the side buttons
  await page.mouse.move(box.x + box.width / 2, y);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * 0.25, y, { steps: 8 });
  await page.mouse.up();
  await expect.poll(async () => Number(await range.inputValue())).toBeGreaterThanOrEqual(22);
  expect(Number(await range.inputValue())).toBeLessThanOrEqual(28);
  await viewer.getByRole("img", { name: "rio-03.jpg", exact: true }).click();
  await expect(viewer.getByRole("button", { name: "Tela cheia", pressed: false })).toBeVisible();
  await expect(viewer).not.toHaveClass(/immersive/);
  expect(await page.evaluate(() => document.fullscreenElement)).toBeNull();
});

test("the page behind the viewer does not scroll, so it shows no scrollbar", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 300 }); // the folder page is taller than this
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  const scrolls = () => page.evaluate(() => getComputedStyle(document.documentElement).overflowY !== "hidden" && document.documentElement.scrollHeight > innerHeight);
  expect(await scrolls()).toBe(true);
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const viewer = page.getByRole("dialog", { name: "rio-02.jpg" });
  await expect(viewer).toBeVisible();
  expect(await scrolls()).toBe(false);
  await viewer.getByRole("button", { name: "Fechar" }).click();
  await expect(viewer).toBeHidden();
  expect(await scrolls()).toBe(true);
});

test("puts a photo in full screen and back", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const viewer = page.getByRole("dialog", { name: "rio-02.jpg" });
  await viewer.getByRole("button", { name: "Tela cheia" }).click();
  await expect(viewer.getByRole("button", { name: "Sair da tela cheia", pressed: true })).toBeVisible();
  // real full screen where the browser grants it, else the immersive fallback (the panel goes away)
  const real = await page.evaluate(() => document.fullscreenElement?.classList.contains("viewer-stage") ?? false);
  if (!real) await expect(viewer).toHaveClass(/immersive/);
  await viewer.getByRole("button", { name: "Próxima foto" }).click();
  const next = page.getByRole("dialog", { name: "criciuma-01.jpg" }); // the dialog is named after the photo
  await expect(next.getByRole("button", { name: "Sair da tela cheia", pressed: true })).toBeVisible(); // navigating keeps it
  await next.getByRole("button", { name: "Sair da tela cheia" }).click();
  await expect(next.getByRole("button", { name: "Tela cheia", pressed: false })).toBeVisible();
  expect(await page.evaluate(() => document.fullscreenElement)).toBeNull();
  await expect(next).not.toHaveClass(/immersive/);
  // a click on the photo itself does the same as the button, and the cursor says so
  const shot = next.getByRole("img", { name: "criciuma-01.jpg" });
  await expect(shot).toHaveCSS("cursor", "zoom-in");
  await shot.click();
  await expect(next.getByRole("button", { name: "Sair da tela cheia", pressed: true })).toBeVisible();
  await expect(shot).toHaveCSS("cursor", "zoom-out");
  await next.getByRole("img", { name: "criciuma-01.jpg" }).click();
  await expect(next.getByRole("button", { name: "Tela cheia", pressed: false })).toBeVisible();
  console.log(`full screen e2e (${tag(page)}): ${real ? "real" : "immersive"}`);
});

test("opens a folder and a photo, favorites it and puts it in a new album", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await expect(page.getByRole("heading", { name: "Serra Catarinense" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "6 de setembro de 2026" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "7 de setembro de 2026" })).toBeVisible();
  await expect(page.getByRole("img", { name: "rio-01.jpg" })).toHaveJSProperty("naturalWidth", 640); // the thumbnail loaded

  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const viewer = page.getByRole("dialog", { name: "rio-02.jpg" });
  await expect(viewer.getByText("ISO 400")).toBeVisible();
  await expect(viewer.getByText("1/250 s")).toBeVisible();
  await viewer.getByRole("button", { name: "Próxima foto" }).click();
  await expect(page.getByRole("dialog", { name: "criciuma-01.jpg" })).toBeVisible();
  await page.keyboard.press("ArrowLeft");
  await expect(page.getByRole("dialog", { name: "rio-02.jpg" })).toBeVisible();

  await viewer.getByRole("button", { name: "Favorita" }).click();
  await expect(viewer.getByRole("button", { name: "Favorita", pressed: true })).toBeVisible();

  await viewer.getByRole("button", { name: "Adicionar a um álbum" }).click();
  await expect(page.getByText("Você ainda não tem álbuns")).toBeVisible();
  await page.getByRole("dialog", { name: "Adicionar a um álbum" }).getByRole("button", { name: "Fechar" }).click();
  await page.keyboard.press("Escape"); // closes the viewer; the focus goes back to the photo it came from
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toBeFocused();

  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Álbuns" }).click();
  await page.getByRole("button", { name: "Novo álbum" }).click();
  await page.getByLabel("Nome do álbum").fill("Serra");
  await page.getByRole("button", { name: "Criar" }).click();
  await page.getByRole("link", { name: /Serra/ }).waitFor();

  await nav.getByRole("link", { name: "Galeria" }).click();
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  await page.getByRole("button", { name: "Adicionar a um álbum" }).click();
  await page.getByRole("dialog", { name: "Adicionar a um álbum" }).getByRole("button", { name: /Serra/ }).click();
  await expect(page.getByText("Foto adicionada a Serra").first()).toBeVisible(); // the page and the closing sheet each have a toast region
  await page.keyboard.press("Escape");

  await nav.getByRole("link", { name: "Álbuns" }).click();
  await page.getByRole("link", { name: /Serra/ }).click();
  await expect(page.getByRole("heading", { name: "Serra", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const again = page.getByRole("dialog", { name: "rio-02.jpg" });
  await expect(again.getByRole("button", { name: "Favorita", pressed: true })).toBeVisible(); // it stuck
  await again.getByRole("button", { name: "Favorita" }).click(); // undo, so the other viewport starts clean
  await expect(again.getByRole("button", { name: "Favorita", pressed: false })).toBeVisible();
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Excluir álbum" }).click();
  await page.getByRole("button", { name: "Confirmar exclusão" }).click();
  await expect(page.getByText(/Nenhum álbum ainda/)).toBeVisible();
});

test("Fotos shows every photo by day, filters by type and favorites, and opens one in the viewer", async ({ page }) => {
  await signIn(page);
  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Fotos" }).click();
  await expect(page).toHaveURL(/\/fotos$/);
  await expect(page.getByRole("heading", { name: "Fotos", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "7 de setembro de 2026" })).toBeVisible(); // newest day first
  await expect(page.getByRole("heading", { name: "6 de setembro de 2026" })).toBeVisible();
  await expect(page.getByRole("img", { name: "rio-01.jpg" })).toHaveJSProperty("naturalWidth", 640);

  const filters = page.getByRole("button", { name: "Filtros", exact: true });
  const filter = async () => { // on a phone the fields sit behind the Filtros button, in a sheet
    if (await filters.isVisible()) await filters.click();
    return page.getByRole("dialog", { name: "Filtros" }).or(page.locator(".filters")).first();
  };
  const close = async () => { if (await filters.isVisible()) await page.getByRole("dialog", { name: "Filtros" }).getByRole("button", { name: "Fechar" }).click(); };

  let f = await filter();
  await f.getByLabel("Tipo").selectOption("video");
  await expect(page).toHaveURL(/kind=video/);
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toHaveCount(0); // an upload of another test may be a video, so no empty state here
  await f.getByLabel("Tipo").selectOption("photo");
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toBeVisible();
  await f.getByRole("button", { name: "Limpar filtros" }).click();
  await expect(page).toHaveURL(/\/fotos$/);
  await close();

  await expect(page.getByRole("button", { name: "Abrir rio-01.jpg, 3 estrelas" }).getByText("★3")).toBeVisible(); // seeded with 3 stars
  f = await filter();
  await f.getByLabel("Estrelas").selectOption("3");
  await expect(page).toHaveURL(/rating_min=3/);
  await expect(page.getByRole("button", { name: "Abrir rio-01.jpg" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toHaveCount(0);
  await f.getByRole("button", { name: "Limpar filtros" }).click();
  await expect(page).toHaveURL(/\/fotos$/);
  await close();

  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const viewer = page.getByRole("dialog", { name: "rio-02.jpg" });
  await viewer.getByRole("button", { name: "Favorita" }).click();
  await expect(viewer.getByRole("button", { name: "Favorita", pressed: true })).toBeVisible();
  await page.keyboard.press("Escape");

  f = await filter();
  await f.getByRole("switch", { name: "Só favoritas" }).click();
  await expect(page).toHaveURL(/favorite=1/);
  await expect(page.getByRole("button", { name: "Abrir rio-02.jpg" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir rio-01.jpg" })).toHaveCount(0);
  await close();
  await page.getByRole("button", { name: "Abrir rio-02.jpg" }).click();
  const again = page.getByRole("dialog", { name: "rio-02.jpg" });
  await expect(again.getByText("ISO 400")).toBeVisible();
  await expect(page).toHaveURL(/favorite=1&foto=2$/); // the filters stay in the URL with the viewer open
  await again.getByRole("button", { name: "Favorita" }).click(); // undo, so the other viewport starts clean
  await expect(again.getByRole("button", { name: "Favorita", pressed: false })).toBeVisible();
  await page.keyboard.press("Escape");
});

test("/healthz answers ok", async ({ request }) => {
  const res = await request.get("/healthz");
  expect(res.status()).toBe(200);
  expect(await res.text()).toBe("ok");
});

// The bucket is the fake S3 (cmd/fakes3). Each viewport uses its own event name and its own bytes, so the two runs
// do not find each other's files.
test("sends two files (one already there), survives a reload in the middle of a big one and finishes it", async ({ page }, info) => {
  const tag = info.project.name;
  const photo = readFileSync("../internal/thumbs/testdata/photo.jpg");
  const jpg = Buffer.concat([photo, Buffer.from(`\n${tag}`)]); // a JPEG that is unique to this viewport
  const clip = Buffer.alloc(10 * 1024 * 1024 + 1, tag === "mobile" ? 7 : 9); // 2 parts of 10 MiB

  await signIn(page);
  const openSheet = async () => {
    await page.getByRole("button", { name: "Enviar fotos" }).filter({ visible: true }).click();
    return page.getByRole("dialog", { name: "Enviar fotos" });
  };
  let sheet = await openSheet();
  await sheet.getByLabel("Evento").fill(`E2E ${tag}`);
  await sheet.getByLabel("Local").fill("Quintal");

  // the same bytes under two names: the first is sent, the second is "Já existe"
  await sheet.getByLabel("Arquivos", { exact: true }).setInputFiles([
    { name: "foto.jpg", mimeType: "image/jpeg", buffer: jpg },
    { name: "copia.jpg", mimeType: "image/jpeg", buffer: jpg },
  ]);
  await sheet.getByRole("button", { name: "Enviar 2 arquivos" }).click();
  const list = sheet.getByRole("list", { name: "Fila de envio" });
  await expect(list.getByRole("listitem").filter({ hasText: "foto.jpg" }).getByText("Enviado")).toBeVisible();
  await expect(list.getByRole("listitem").filter({ hasText: "copia.jpg" }).getByText("Já existe")).toBeVisible();
  await sheet.getByRole("button", { name: "Fechar" }).click();
  await expect(page.getByRole("link", { name: new RegExp(`E2E ${tag}`) })).toBeVisible(); // the gallery refreshed by itself

  // a big file: part 1 goes through, part 2 never answers, and the page is reloaded
  const parts: string[] = [];
  page.on("request", (r) => r.method() === "PUT" && r.url().includes("partNumber") && parts.push(new URL(r.url()).searchParams.get("partNumber") ?? ""));
  await page.route(/partNumber=2/, (route) => (route.request().method() === "OPTIONS" ? route.continue() : undefined)); // held on purpose
  sheet = await openSheet();
  await sheet.getByLabel("Arquivos", { exact: true }).setInputFiles({ name: "clipe.mov", mimeType: "video/quicktime", buffer: clip });
  await sheet.getByRole("button", { name: "Enviar" }).click();
  await expect.poll(() => parts).toContain("2"); // part 2 started, so part 1 was PUT too
  await expect.poll(() => parts).toContain("1");
  await page.waitForTimeout(500); // let part 1 finish
  await page.reload();
  await page.unroute(/partNumber=2/);
  parts.length = 0;

  sheet = await openSheet();
  await expect(sheet.getByText("Envios em andamento")).toBeVisible();
  const [chooser] = await Promise.all([page.waitForEvent("filechooser"), sheet.getByRole("button", { name: "Continuar clipe.mov" }).click()]);
  await expect(sheet.getByLabel("Evento")).toHaveValue(`E2E ${tag}`); // the form came back from the unfinished upload's folder
  await chooser.setFiles({ name: "clipe.mov", mimeType: "video/quicktime", buffer: clip });
  await sheet.getByRole("button", { name: "Enviar" }).click();
  await expect(sheet.getByRole("list", { name: "Fila de envio" }).getByText("Enviado")).toBeVisible();
  expect(parts).toEqual(["2"]); // only the missing part was sent again
  await expect(sheet.getByText("Envios em andamento")).toHaveCount(0);
});

test("deletes a photo, sees it in the Lixeira and restores it", async ({ page }) => {
  await signIn(page);
  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: "Abrir criciuma-01.jpg" }).click();
  const viewer = page.getByRole("dialog", { name: "criciuma-01.jpg" });
  await viewer.getByRole("button", { name: "Excluir foto" }).click();
  await viewer.getByRole("button", { name: "Confirmar exclusão" }).click();
  const prev = page.getByRole("dialog", { name: "rio-02.jpg" }); // it moved to the previous photo: the deleted one was the last
  await expect(prev).toBeVisible();
  await expect(prev.getByText("Foto excluída")).toBeVisible();
  await page.waitForTimeout(300); // the toast has finished rising
  await page.screenshot({ path: `${shots}/${tag(page)}-delete.png` });
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "Abrir criciuma-01.jpg" })).toHaveCount(0);

  await nav.getByRole("link", { name: "Lixeira" }).click();
  await expect(page.getByRole("heading", { name: "Lixeira" })).toBeVisible();
  await expect(page.getByText("Restam 30 dias")).toBeVisible();
  await expect(page.getByRole("img", { name: "criciuma-01.jpg" })).toHaveJSProperty("naturalWidth", 640);
  await page.screenshot({ path: `${shots}/${tag(page)}-lixeira.png` });
  await page.getByRole("button", { name: "Restaurar criciuma-01.jpg" }).click();
  await expect(page.getByText(/A Lixeira está vazia/)).toBeVisible();

  await nav.getByRole("link", { name: "Galeria" }).click();
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await expect(page.getByRole("button", { name: "Abrir criciuma-01.jpg" })).toBeVisible();
});

test("moves a folder to a new name and the objects follow", async ({ page, request }, info) => {
  const name = info.project.name;
  const photo = readFileSync("../internal/thumbs/testdata/photo.jpg");
  await signIn(page);
  await page.getByRole("button", { name: "Enviar fotos" }).filter({ visible: true }).click();
  const sheet = page.getByRole("dialog", { name: "Enviar fotos" });
  await sheet.getByLabel("Evento").fill(`Mover ${name}`);
  await sheet.getByLabel("Arquivos", { exact: true }).setInputFiles({ name: "m.jpg", mimeType: "image/jpeg", buffer: Buffer.concat([photo, Buffer.from(`\nmove-${name}`)]) });
  await sheet.getByRole("button", { name: "Enviar" }).click();
  await expect(sheet.getByText("Enviado")).toBeVisible();
  await sheet.getByRole("button", { name: "Fechar" }).click();

  await page.getByRole("link", { name: new RegExp(`Mover ${name}`) }).click();
  await page.getByRole("button", { name: "Mover ou renomear" }).click();
  const move = page.getByRole("dialog", { name: "Mover pasta" });
  await move.getByLabel("Evento").fill(`Movido ${name}`);
  await move.getByRole("button", { name: "Mover" }).click();
  await expect(page.getByText("Pasta movida")).toBeVisible();
  await expect(page.getByRole("heading", { name: `Movido ${name}` })).toBeVisible();

  // the date in the key is the one the photo's EXIF carries (2024-05), not today's
  const bucket = await (await request.get("http://127.0.0.1:18081/e2e-bucket?list-type=2")).text();
  expect(bucket).toContain(`2024/2024-05_Movido-${name}/2-Exports/m.jpg`);
  expect(bucket).not.toContain(`2024-05_Mover-${name}/`);
});

// A link with a password, seen by a visitor in a browser that has no session: the wrong and then the right password,
// thumbnails, a download, and the generic page once the admin revokes it. The bucket holds the one object that is downloaded.
test("shares a folder with a password; a visitor with no session opens it, downloads, and the link dies when revoked", async ({ page, browser, request }, info) => {
  const photo = readFileSync("../internal/thumbs/testdata/photo.jpg");
  await request.put("http://127.0.0.1:18081/e2e-bucket/2026/2026-09_Serra-Catarinense/2026-09-06_Rio-do-Rastro/rio-01.jpg", { data: photo });
  await signIn(page);
  await page.getByRole("link", { name: /Serra Catarinense/ }).click();
  await page.getByRole("button", { name: "Criar link" }).click();
  const sheet = page.getByRole("dialog", { name: "Criar link" });
  await sheet.getByLabel("Senha").fill("segredo-123");
  await sheet.getByRole("button", { name: "JPEG" }).click();
  await sheet.getByRole("button", { name: "Criar link" }).click();
  await expect(sheet.getByText("Copie agora, o link não aparece de novo.")).toBeVisible();
  const link = await sheet.getByLabel("Link").inputValue();
  expect(link).toMatch(/\/s\/[\w-]{43}$/);
  await sheet.getByRole("button", { name: "Concluir" }).click();

  // the Links screen lists it, without the address
  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Links" }).click();
  await expect(page.getByText(/Pasta · Senha · JPEG · Sem localização/).first()).toBeVisible();
  await expect(page.getByText(link.split("/s/")[1])).toHaveCount(0);
  await page.screenshot({ path: `${shots}/${tag(page)}-links.png` });

  const visitor = await browser.newContext({ ...info.project.use, extraHTTPHeaders: fakeIP() });
  const v = await visitor.newPage();
  await v.goto(new URL(link).pathname);
  await expect(v.getByRole("heading", { name: "Este link é protegido por senha" })).toBeVisible();
  await expect(v.getByRole("link", { name: /Ajustes|Galeria|Links/ })).toHaveCount(0); // nothing of the admin
  await v.screenshot({ path: `${shots}/${tag(page)}-visitor-password.png` });
  await v.getByLabel("Senha").fill("errada-errada");
  await v.getByRole("button", { name: "Abrir" }).click();
  await expect(v.getByRole("alert")).toHaveText("Não foi possível abrir o link com esta senha");
  await v.getByLabel("Senha").fill("segredo-123");
  await v.getByRole("button", { name: "Abrir" }).click();

  await expect(v.getByRole("heading", { name: "Serra Catarinense" })).toBeVisible();
  await expect(v.getByRole("heading", { name: "7 de setembro de 2026" })).toBeVisible();
  await expect(v.getByRole("img", { name: "rio-01.jpg" })).toHaveJSProperty("naturalWidth", 640); // thumbnails come through the share's route
  await expect(v.getByRole("link", { name: "Baixar tudo (ZIP)" })).toBeVisible();
  await v.screenshot({ path: `${shots}/${tag(page)}-visitor-grid.png` });
  expect((await visitor.cookies()).map((c) => c.name)).toEqual(["fotografia_share"]); // the only cookie, and not the session
  await v.goto("/api/folders"); // the visitor's browser is no admin
  await expect(v.locator("body")).toContainText("unauthenticated");
  await v.goBack();

  await v.getByRole("button", { name: "Abrir rio-01.jpg" }).click();
  await expect(v.getByRole("dialog", { name: "rio-01.jpg" })).toBeVisible();
  await v.screenshot({ path: `${shots}/${tag(page)}-visitor-viewer.png` });
  const [download] = await Promise.all([v.waitForEvent("download"), v.getByRole("link", { name: "Baixar JPEG" }).click()]);
  expect(download.suggestedFilename()).toBe("rio-01.jpg");
  expect((await readFileSync((await download.path())!)).length).toBeGreaterThan(1000);
  await v.keyboard.press("Escape");
  await expect(v.getByRole("dialog")).toHaveCount(0);

  await page.getByRole("button", { name: /^Revogar o link de Serra Catarinense/ }).first().click();
  await page.getByRole("button", { name: /^Confirmar a revogação/ }).click();
  await expect(page.getByText(/Revogado/).first()).toBeVisible();
  await v.reload();
  await expect(v.getByRole("heading", { name: "Este link não está disponível" })).toBeVisible();
  await expect(v.getByRole("img")).toHaveCount(0);
  await visitor.close();
});

// A link that ends by itself: it opens while it lives and gives the same generic page after its date.
test("a link with an end date stops working once it passes", async ({ page, browser }, info) => {
  await signIn(page);
  const endsAt = Date.now() + 6000;
  const res = await page.request.post("/api/shares", { data: { target_type: "folder", target_id: 2, can_download: "none", expires_at: new Date(endsAt).toISOString() } });
  expect(res.status()).toBe(201);
  const { path } = await res.json();
  const visitor = await browser.newContext({ ...info.project.use, extraHTTPHeaders: fakeIP() });
  const v = await visitor.newPage();
  await v.goto(path);
  await expect(v.getByRole("heading", { name: "Serra Catarinense" })).toBeVisible();
  await expect(v.getByRole("link", { name: /Baixar/ })).toHaveCount(0); // view only
  await v.waitForTimeout(Math.max(0, endsAt - Date.now()) + 500);
  await v.reload();
  await expect(v.getByRole("heading", { name: "Este link não está disponível" })).toBeVisible();
  await visitor.close();
});

// "original" without strip_gps sends the browser to a presigned bucket URL: a navigation, so the CSP needs no change for it.
test("an original download follows the redirect to the bucket", async ({ page, browser, request }, info) => {
  const photo = readFileSync("../internal/thumbs/testdata/photo.jpg");
  await request.put("http://127.0.0.1:18081/e2e-bucket/2026/2026-09_Serra-Catarinense/2026-09-06_Rio-do-Rastro/rio-01.jpg", { data: photo });
  await signIn(page);
  const res = await page.request.post("/api/shares", { data: { target_type: "asset", target_id: 1, can_download: "original", strip_gps: false } });
  const { path } = await res.json();
  const visitor = await browser.newContext({ ...info.project.use, extraHTTPHeaders: fakeIP() });
  const v = await visitor.newPage();
  await v.goto(path);
  await expect(v.getByRole("heading", { name: "rio-01.jpg" })).toBeVisible();
  await expect(v.getByRole("link", { name: "Baixar tudo (ZIP)" })).toHaveCount(0); // one photo has no ZIP
  await v.getByRole("button", { name: "Abrir rio-01.jpg" }).click();
  await v.getByRole("link", { name: "Baixar original" }).click();
  // the fake bucket has no Content-Disposition (B2 does), so the browser shows the file instead of saving it
  await v.waitForURL(/127\.0\.0\.1:18081\/e2e-bucket\/.*X-Amz-Expires=300/);
  expect((await (await v.context().request.get(v.url())).body()).length).toBe(photo.length);
  await visitor.close();
});

test("Ajustes keeps the automatic index schedule after a reload", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: "Ajustes" }).filter({ visible: true }).click();
  const mode = page.getByLabel("Indexação automática");
  for (const [label, value] of [["A cada 6 horas", "every6h"], ["Desligada", "off"]]) { // ends off, so no run starts under the tests after it
    await mode.selectOption({ label });
    await expect(page.getByText("Ajuste salvo")).toBeVisible();
    await page.reload();
    await expect(mode).toHaveValue(value);
  }
});

test("Ajustes shows the bucket status and Indexar agora reports the counts", async ({ page }) => {
  await signIn(page);
  await page.getByRole("link", { name: "Ajustes" }).filter({ visible: true }).click();
  await expect(page.getByText("Armazenamento configurado")).toBeVisible();
  await expect(page.getByRole("button", { name: "Indexar agora" })).toBeEnabled();
  await page.screenshot({ path: `${shots}/${tag(page)}-ajustes.png` });
  // Relies on playwright.config.ts: workers 1, fullyParallel false, the mobile project last, and this test last in the file.
  // The seeded photos have no object in the fake bucket, so an index run hides or rewrites them and breaks the
  // tests after it. Only the phone project runs last, so only it presses the button.
  if (tag(page) !== "phone") return;
  await page.getByRole("button", { name: "Indexar agora" }).click();
  await expect(page.getByText(/\d+ novos? · \d+ alterados? · \d+ ocultos? · \d+ movidos? · \d+ duplicados? · \d+ falhas?/)).toBeVisible();
  await page.screenshot({ path: `${shots}/${tag(page)}-ajustes-indexado.png` });
});
