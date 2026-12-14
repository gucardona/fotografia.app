import { DatabaseSync } from "node:sqlite";

export const email = "ana@example.com";
export const password = "senha-de-teste-123";
// bcrypt (cost 10) of the password above: a test-only value, so no admin command is needed to sign in.
const hash = "$2a$10$qzgpLuvps25TPywbbei2h.qD/130Qlyz7mgCDF0JoJYY2mHtfu3pq";

/** Runs once the server is up (Playwright starts webServer first): adds the one admin straight into the fresh database. */
export default function globalSetup() {
  const db = new DatabaseSync("e2e-data/fotografia.db");
  db.prepare("INSERT INTO users (name, email, password_hash) VALUES (?, ?, ?)").run("Ana Souza", email, hash);
  db.close();
}
