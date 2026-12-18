import { copyFileSync, mkdirSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";

export const password = "senha-de-teste-123";
// bcrypt (cost 10) of the password above: a test-only value, so the suite does not need the set-password command.
const hash = "$2a$10$qzgpLuvps25TPywbbei2h.qD/130Qlyz7mgCDF0JoJYY2mHtfu3pq";

// The library the gallery tests browse: one event with two days. Rows and thumbnail files are written straight
// into the fresh database and the thumbnail directory, since the e2e server has no bucket.
const day = "2026/2026-09_Serra-Catarinense/2026-09-06_Rio-do-Rastro";
const photos = [
  { id: 1, name: "rio-01.jpg", taken: "2026-09-06T09:30:00" },
  { id: 2, name: "rio-02.jpg", taken: "2026-09-06T10:15:00" },
  { id: 3, name: "criciuma-01.jpg", taken: "2026-09-07T16:40:00" },
  // a RAW and its export, under the day: one tile in the event, the RAW alone in 1-Originals; first of the day, so "Próxima foto" from rio-02 still lands on criciuma-01
  { id: 5, name: "2-Exports/rio-03.jpg", taken: "2026-09-06T08:00:00", folder: 5 }, // before the RAW that points to it
  { id: 4, name: "1-Originals/rio-03.ARW", taken: "2026-09-06T08:00:00", folder: 4, edit: 5 },
  { id: 6, name: "1-Originals/rio-04.ARW", taken: "2026-09-06T07:00:00", folder: 4 }, // never edited: only under Não editadas
];

/** Runs once the server is up (Playwright starts webServer first): adds the one admin (the users row whose identity column is "admin") and the library straight into the fresh database. */
export default function globalSetup() {
  const db = new DatabaseSync("e2e-data/fotografia.db");
  db.prepare("INSERT INTO users (name, email, password_hash) VALUES (?, ?, ?)").run("Admin", "admin", hash);
  db.exec(`INSERT INTO folders (id, parent_id, name, path) VALUES (1, NULL, '2026', '2026'),
    (2, 1, '2026-09_Serra-Catarinense', '2026/2026-09_Serra-Catarinense'), (3, 2, '2026-09-06_Rio-do-Rastro', '${day}'),
    (4, 3, '1-Originals', '${day}/1-Originals'), (5, 3, '2-Exports', '${day}/2-Exports')`);
  db.exec("INSERT INTO settings (key, value) VALUES ('auto_index', 'off')"); // the seeded photos have no object in the bucket: an automatic run would hide them
  const exif = JSON.stringify({ Make: "SONY", Model: "ILCE-7M4", LensModel: "FE 35mm F1.8", ISO: "400", FNumber: "2.8", ExposureTime: "1/250", FocalLength: "35.0 mm" });
  for (const p of photos) {
    db.prepare("INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, mime, width, height, taken_at, day, exif_json, rating, label, edit_id) VALUES (?, ?, ?, 'photo', ?, 1, 'e', 'image/jpeg', 640, 427, ?, ?, ?, ?, ?, ?)")
      .run(p.id, p.folder ?? 3, `${day}/${p.name}`, `sha-${p.id}`, p.taken, p.taken.slice(0, 10), exif, p.id === 1 ? 3 : null, p.id === 1 ? "Vermelho" : null, p.edit ?? null); // the server filled day at start, before these rows existed
    mkdirSync(`e2e-data/thumbs/${p.id}`, { recursive: true });
    for (const size of ["small", "large"]) copyFileSync("../internal/thumbs/testdata/photo.jpg", `e2e-data/thumbs/${p.id}/${size}.jpg`);
  }
  db.close();
}
