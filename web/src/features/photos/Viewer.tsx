import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api } from "../../api/client";
import { useAlbums, useAsset } from "../../api/queries";
import type { AssetDetail, AssetItem } from "../../api/types";
import { errorMessage, useAction } from "../../hooks/useAction";
import { useFullscreen } from "../../lib/useFullscreen";
import { dayLabel, prettyFolder } from "../../lib/format";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { Sheet } from "../../ui/Sheet";
import { ConfirmButton } from "../../ui/ConfirmButton";
import { Segmented } from "../../ui/Segmented";
import { ToastView, useToast } from "../../ui/Toast";
import { ShareButton } from "./ShareSheet";
import { Compare } from "./Compare";
import { Thumb } from "./PhotoGrid";

/** Which member of an edited/RAW pair the viewer shows ("compare" shows both). */
export type Mode = "edit" | "raw" | "compare";

/**
 * A photo at full size in a modal dialog (focus trap, Esc, and focus back to the thumbnail it came from, all native):
 * previous and next in the list it was opened from, the favorite mark, the download, the albums, and what the camera
 * recorded. A video shows its frame and the download, nothing more. `onMore` asks the list for its next page.
 */
export function Viewer({ assets, loaded, id, onSelect, onClose, onMore }: {
  assets: AssetItem[];
  /** The list has no more pages to load: an id that is not in it is not in this folder or album. */
  loaded: boolean;
  id: number;
  onSelect: (id: number) => void;
  onClose: () => void;
  onMore?: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const closed = useRef(false); // Chromium can report the close of a dialog that holds another dialog twice; going Back twice would leave the folder
  const [albumsOpen, setAlbumsOpen] = useState(false);
  const [mode, setMode] = useState<Mode>("edit");
  const i = assets.findIndex((a) => a.id === id);
  const item = assets[i];
  const prev = assets[i - 1];
  const next = assets[i + 1];
  const { data: d, isError } = useAsset(id);
  const qc = useQueryClient();
  const toast = useToast();
  const missing = isError || (loaded && i === -1);
  const photo = !missing && (item?.kind ?? d?.kind) !== "video";
  const fs = useFullscreen(stage, photo && !albumsOpen);
  const rawId = item?.raw_id ?? d?.raw_id ?? null;
  const shownId = mode === "raw" && rawId ? rawId : id;
  const { data: shown } = useAsset(shownId);
  const comparing = !missing && !!rawId && mode === "compare";
  const known = !!(item ?? d);
  // the mode carries over to the next photo only when it has a RAW too
  useEffect(() => { if (known && !rawId && mode !== "edit") setMode("edit"); }, [known, rawId, mode]);

  useEffect(() => {
    const dlg = ref.current;
    if (!dlg) return;
    if (!dlg.open) dlg.showModal();
    return () => { if (dlg.open) dlg.close(); };
  }, []);
  useEffect(() => { if (onMore && i >= assets.length - 3) onMore(); }, [i, assets.length, onMore]);

  // on the document, not the dialog: a button that turns disabled (the last photo's "next") drops the focus to the body
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.metaKey || e.ctrlKey || e.shiftKey || albumsOpen) return; // browser shortcuts, and the album sheet's own keys
      if (e.target instanceof HTMLInputElement && e.target.type === "range") return; // the compare line's own arrows
      if (e.key === "ArrowLeft" && prev) onSelect(prev.id);
      if (e.key === "ArrowRight" && next) onSelect(next.id);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [prev, next, onSelect, albumsOpen]);

  // the photo goes to the trash; the viewer moves on to the neighbour (or closes) and the toast can bring it back
  const trashed = (gone: number) => {
    const to = next ?? prev;
    if (gone !== id) setMode("edit"); // the RAW went: the edit stays on screen
    else if (to) onSelect(to.id);
    else ref.current?.close();
    toast("Foto excluída", { action: { label: "Desfazer", run: () => void api.post(`/assets/${gone}/restore`).then(() => qc.invalidateQueries(), (e) => toast(errorMessage(e))) } });
    void qc.invalidateQueries();
  };

  return (
    <dialog ref={ref} className={fs.immersive ? "viewer immersive" : "viewer"} aria-label={item?.name ?? d?.name ?? "Foto"} onCancel={fs.onCancel} onClose={() => { if (!closed.current) { closed.current = true; onClose(); } }}>
      {/* biome-ignore lint/a11y/useKeyWithClickEvents lint/a11y/noStaticElementInteractions: a mouse and touch shortcut; the button and the f key do the same */}
      <div ref={stage} className={photo && !comparing ? "viewer-stage tappable" : "viewer-stage"} onClick={photo && !comparing ? fs.onPhotoClick : undefined}>
        <button type="button" className="icon-btn viewer-close" aria-label="Fechar" onClick={() => ref.current?.close()}>✕</button>
        {photo && <button type="button" className="icon-btn viewer-full" aria-label={fs.on ? "Sair da tela cheia" : "Tela cheia"} aria-pressed={fs.on} onClick={fs.toggle}>⛶</button>}
        {i >= 0 && <button type="button" className="icon-btn viewer-nav prev" aria-label="Foto anterior" disabled={!prev} onClick={() => prev && onSelect(prev.id)}>‹</button>}
        {!missing && rawId && <div className="viewer-mode"><Segmented label="Versão" value={mode} onChange={setMode} options={[{ value: "edit", label: "Editada" }, { value: "raw", label: "RAW" }, { value: "compare", label: "Comparar" }]} /></div>}
        {missing ? <p className="viewer-error" role="alert">Esta foto não está mais disponível.</p> : comparing ? <Compare rawSrc={`/api/assets/${rawId}/thumb/large`} editSrc={`/api/assets/${id}/thumb/large`} name={item?.name ?? d?.name ?? ""} /> : <Thumb asset={{ id: shownId, name: (shownId === id ? item?.name ?? d?.name : shown?.name ?? `${item?.name ?? d?.name ?? ""} (RAW)`) ?? "" }} size="large" />}
        {i >= 0 && <button type="button" className="icon-btn viewer-nav next" aria-label="Próxima foto" disabled={!next} onClick={() => next && onSelect(next.id)}>›</button>}
      </div>
      <div className="viewer-panel">
        {!missing && (shown ? <Panel d={shown} pair={shownId === id ? rawId : id} onAlbums={() => setAlbumsOpen(true)} onTrashed={trashed} /> : <div className="skeleton" />)}
      </div>
      <AlbumSheet open={albumsOpen} onClose={() => setAlbumsOpen(false)} assetId={shownId} />
      <ToastView />
    </dialog>
  );
}

/** Dot colors of Lightroom's color labels, by name in pt-BR and English; any other name shows its text only. */
const _labelColors: Record<string, string> = {
  vermelho: "#E5484D", red: "#E5484D", amarelo: "#F5C400", yellow: "#F5C400", verde: "#30A46C", green: "#30A46C",
  azul: "#3E63DD", blue: "#3E63DD", roxo: "#8E4EC6", purple: "#8E4EC6",
};

/** Favorite, download, albums, the two-step delete and the camera data of one asset; `pair`, the other member of its pair, shares the favorite. */
function Panel({ d, pair, onAlbums, onTrashed }: { d: AssetDetail; pair: number | null; onAlbums: () => void; onTrashed: (id: number) => void }) {
  const qc = useQueryClient();
  const { run, error } = useAction();
  const toggle = () => run(async () => {
    const res = await api.patch<AssetDetail>(`/assets/${d.id}`, { favorite: !d.favorite });
    qc.setQueryData(["asset", d.id], res);
    if (pair) qc.setQueryData<AssetDetail>(["asset", pair], (o) => o && { ...o, favorite: res.favorite });
    void qc.invalidateQueries({ queryKey: ["folder-assets"] });
    void qc.invalidateQueries({ queryKey: ["album-assets"] });
  });
  const trash = () => run(async () => {
    await api.del(`/assets/${d.id}`);
    onTrashed(d.id);
  });
  const when = d.taken_at ? `${dayLabel(d.taken_at)}, ${d.taken_at.slice(11, 16)}` : "";
  const shot = [d.iso && `ISO ${d.iso}`, d.aperture && `f/${d.aperture}`, d.shutter && `${d.shutter} s`, d.focal_length];
  return (
    <>
      <div className="viewer-actions">
        <button type="button" className="btn ghost" aria-pressed={d.favorite} onClick={() => void toggle()}><span aria-hidden="true">{d.favorite ? "♥ " : "♡ "}</span>Favorita</button>
        <a className="btn ghost" href={`/api/assets/${d.id}/download`}>Baixar original</a>
        <button type="button" className="btn ghost" onClick={onAlbums}>Adicionar a um álbum</button>
        <ShareButton target={{ type: "asset", id: d.id }} />
        <ConfirmButton label="Excluir foto" confirmLabel="Confirmar exclusão" className="btn danger" onConfirm={() => void trash()} />
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {d.kind === "video" && <p className="muted">Vídeo: baixe o arquivo para assistir.</p>}
      <p className="shot">{shot.filter(Boolean).map((t) => <span key={String(t)}>{t}</span>)}</p>
      <ListGroup>
        {d.camera && <ListRow label="Câmera" value={d.camera} />}
        {d.lens && <ListRow label="Lente" value={d.lens} />}
        {!!d.width && !!d.height && <ListRow label="Dimensões" value={`${d.width} × ${d.height}`} />}
        {!!d.rating && <ListRow label="Avaliação" value={<span role="img" aria-label={`${d.rating} de 5 estrelas`}>{"★".repeat(d.rating)}{"☆".repeat(5 - d.rating)}</span>} />}
        {d.label && <ListRow label="Cor" value={<><span className="label-dot" style={{ background: _labelColors[d.label.toLowerCase()] }} aria-hidden="true" />{d.label}</>} />}
        {when && <ListRow label="Tirada em" value={when} />}
        <ListRow label="Pasta" value={d.folder_path.split("/").slice(1).map(prettyFolder).join(" · ")} />
        {d.has_location && <ListRow label="Tem localização" />}
      </ListGroup>
    </>
  );
}

/** The sheet that lists the albums to put the photo in. */
function AlbumSheet({ open, onClose, assetId }: { open: boolean; onClose: () => void; assetId: number }) {
  const albums = useAlbums();
  const qc = useQueryClient();
  const toast = useToast();
  const { run, error } = useAction();
  const add = (id: number, name: string) => run(async () => {
    await api.post(`/albums/${id}/assets`, { asset_id: assetId });
    void qc.invalidateQueries({ queryKey: ["albums"] });
    void qc.invalidateQueries({ queryKey: ["album-assets"] });
    toast(`Foto adicionada a ${name}`);
    onClose();
  });
  return (
    <Sheet open={open} onClose={onClose} label="Adicionar a um álbum">
      <div className="sheet-head">
        <h2 className="sheet-title">Adicionar a um álbum</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {albums.data?.length === 0 && <p className="muted">Você ainda não tem álbuns. Crie um em Álbuns.</p>}
      {!!albums.data?.length && (
        <ListGroup>
          {albums.data.map((a) => <ListRow key={a.id} label={a.name} value={a.count} onClick={() => void add(a.id, a.name)} chevron />)}
        </ListGroup>
      )}
    </Sheet>
  );
}
