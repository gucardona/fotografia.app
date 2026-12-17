import { dayLabel } from "../../lib/format";
import type { AssetItem } from "../../api/types";

/** The small thumbnail of an asset. Lazy: a folder holds hundreds. Named by the file, the only text a photo has. */
export function Thumb({ asset, size = "small", trashed }: { asset: Pick<AssetItem, "id" | "name">; size?: "small" | "large"; trashed?: boolean }) {
  return <img src={`/api/assets/${asset.id}/thumb/${size}${trashed ? "?trash=1" : ""}`} alt={asset.name} loading="lazy" decoding="async" />;
}

/** Photos grouped by their day (the camera's, else the folder's), a heading and a grid each. Assets arrive ordered by day. */
export function PhotoGrid({ assets, onOpen }: { assets: AssetItem[]; onOpen: (id: number) => void }) {
  const days: { label: string; items: AssetItem[] }[] = [];
  for (const a of assets) {
    const label = dayLabel(a.day);
    const last = days[days.length - 1];
    if (last?.label === label) last.items.push(a);
    else days.push({ label, items: [a] });
  }
  return (
    <>
      {days.map((d, n) => (
        <section key={d.label}>
          <h2 className="day" id={`day-${n}`}>{d.label}</h2>
          <ul className="tiles" aria-labelledby={`day-${n}`}>
            {d.items.map((a) => (
              <li key={a.id}>
                <button type="button" className="tile" aria-label={`Abrir ${a.name}${a.favorite ? ", favorita" : ""}${a.rating ? `, ${a.rating} ${a.rating === 1 ? "estrela" : "estrelas"}` : ""}${a.kind === "video" ? ", vídeo" : ""}${a.edited ? ", editada" : ""}`} onClick={() => onOpen(a.id)}>
                  <Thumb asset={a} />
                  {(a.favorite || a.kind === "video") && <span className="tile-mark" aria-hidden="true">{a.favorite ? "♥" : ""}{a.kind === "video" ? "▶" : ""}</span>}
                  {!!a.rating && <span className="tile-stars" aria-hidden="true">★{a.rating}</span>}
                  {(a.raw_id || a.edited) && <span className="tile-pair" aria-hidden="true">{a.raw_id ? "RAW" : "Editada"}</span>}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  );
}
