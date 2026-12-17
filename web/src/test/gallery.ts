import { mockFetch } from "./fixtures";

export const item = (id: number, name: string, taken: string | null, over: Record<string, unknown> = {}) => ({
  id, name, kind: "photo", taken_at: taken, day: taken?.slice(0, 10) ?? null, width: 600, height: 400, favorite: false, rating: null, label: null, ...over,
});

export const tree = [
  { id: 1, name: "2026", path: "2026", count: 4, cover_asset_id: 1, children: [
    { id: 2, name: "2026-09_Serra-Catarinense", path: "2026/2026-09_Serra-Catarinense", count: 3, cover_asset_id: 1, moving: false, children: [] },
    { id: 4, name: "2026-12_Faixa-Preta", path: "2026/2026-12_Faixa-Preta", count: 1, cover_asset_id: 4, moving: false, children: [] },
  ] },
];

export const detail = (over: Record<string, unknown> = {}) => ({
  ...item(1, "rio.jpg", "2026-09-06T11:00:00"), folder_id: 3, folder_path: "2026/2026-09_Serra-Catarinense/2026-09-06_Rio", mime: "image/jpeg", size: 1,
  camera: "SONY ILCE-7M4", lens: "FE 35mm F1.8", iso: "400", aperture: "2.8", shutter: "1/250", focal_length: "35.0 mm", has_location: true, ...over,
});

/** The calls the gallery screens make, answered from these lists; anything else is a 404. `seen` records "METHOD url". */
export function galleryApi(assets = [
  item(2, "a.jpg", "2026-09-06T10:00:00"),
  item(1, "rio.jpg", "2026-09-06T11:00:00"),
  item(3, "c.mp4", "2026-09-07T09:00:00", { kind: "video" }),
  item(9, "sem-data.jpg", null),
], albums: { id: number; name: string; count: number; cover_asset_id: number | null }[] = []) {
  const seen: string[] = [];
  const fetch = mockFetch((url, init) => {
    const m = init.method ?? "GET";
    seen.push(`${m} ${url}`);
    if (url === "/api/me") return { body: { user: { id: 1, name: "Admin" } } };
    if (url === "/api/folders") return { body: tree };
    if (url.startsWith("/api/folders/") && url.includes("/assets")) return { body: { assets, next_cursor: null } };
    const one = url.match(/^\/api\/assets\/(\d+)$/);
    const known = one && assets.find((a) => a.id === Number(one[1]));
    if (one && m === "GET") return known ? { body: detail({ ...known }) } : { status: 404 };
    if (one && m === "DELETE") return { status: 204 };
    if (url.match(/^\/api\/assets\/\d+\/restore$/) && m === "POST") return { status: 204 };
    if (url.match(/^\/api\/folders\/\d+\/move$/) && m === "POST") return { status: 202, body: { job_id: 5 } };
    if (url === "/api/move-jobs/5") return { body: { id: 5, status: "done", error: "" } };
    if (one && m === "PATCH") return { body: detail({ id: Number(one[1]), favorite: JSON.parse(init.body as string).favorite }) };
    if (url === "/api/albums" && m === "GET") return { body: albums };
    if (url === "/api/albums" && m === "POST") {
      const a = { id: 7, name: JSON.parse(init.body as string).name, count: 0, cover_asset_id: null };
      albums.push(a);
      return { status: 201, body: a };
    }
    if (url.match(/^\/api\/albums\/\d+\/assets$/) && m === "GET") return { body: { assets, next_cursor: null } };
    if (url.match(/^\/api\/albums\/\d+\/assets$/) && m === "POST") return { status: 204 };
    if (url.match(/^\/api\/albums\/\d+$/) && m !== "GET") return { status: m === "DELETE" ? 204 : 200, body: albums[0] };
    return { status: 404 };
  });
  return { fetch, seen };
}
