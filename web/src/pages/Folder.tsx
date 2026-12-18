import { useState } from "react";
import { Link, useParams } from "react-router";
import { useFolderAssets, useFolders } from "../api/queries";
import type { FolderNode } from "../api/types";
import { PageBar } from "../app/PageBar";
import { ShareButton } from "../features/photos/ShareSheet";
import { MoveSheet } from "../features/upload/MoveSheet";
import { EditedTabs, useEditedTab } from "../features/photos/EditedTabs";
import { PhotoGrid } from "../features/photos/PhotoGrid";
import { Viewer } from "../features/photos/Viewer";
import { useViewerParam } from "../hooks/useViewerParam";
import { prettyFolder } from "../lib/format";

const find = (list: FolderNode[] | undefined, id: number): FolderNode | undefined =>
  list?.reduce<FolderNode | undefined>((hit, f) => hit ?? (f.id === id ? f : find(f.children, id)), undefined);

/** One folder as a grid of everything in it and under it, by day. The open photo lives in the URL (?foto=) so Back closes it. */
export function Folder() {
  const id = Number(useParams().id);
  const folders = useFolders();
  const tab = useEditedTab(String(id));
  const q = useFolderAssets(id, tab.edited);
  const viewer = useViewerParam();
  const [moving, setMoving] = useState(false);
  const folder = find(folders.data, id);
  const assets = q.data?.pages.flatMap((p) => p.assets) ?? [];
  const more = q.hasNextPage ? () => { if (!q.isFetchingNextPage) void q.fetchNextPage(); } : undefined;

  return (
    <>
      <PageBar title={prettyFolder(folder?.name ?? "Pasta")} />
      <Link className="link" to="/">‹ Galeria</Link>
      <EditedTabs counts={q.data?.pages[0]?.counts} tab={tab} />
      {folder?.moving && <span className="badge" role="status">movendo…</span>}
      {q.isPending && <div className="skeleton" />}
      {q.isError && <p className="error" role="alert">Não foi possível carregar as fotos.</p>}
      {q.data && assets.length === 0 && <div className="empty"><p>{tab.tab === "todas" ? "Nenhuma foto nesta pasta." : "Nenhuma foto nesta aba."}</p></div>}
      <PhotoGrid assets={assets} onOpen={viewer.show} />
      {more && <div className="actions"><button type="button" className="btn ghost" disabled={q.isFetchingNextPage} onClick={more}>Carregar mais fotos</button></div>}
      {folder && <div className="actions"><ShareButton target={{ type: "folder", id }} /></div>}
      {folder?.path.includes("/") && (
        <div className="actions"><button type="button" className="btn ghost" disabled={folder.moving} onClick={() => setMoving(true)}>Mover ou renomear</button></div>
      )}
      {folder && <MoveSheet open={moving} onClose={() => setMoving(false)} folder={folder} />}
      {viewer.open && (
        <Viewer assets={assets} loaded={q.isSuccess && !q.hasNextPage} id={viewer.open} onMore={more} onSelect={viewer.select} onClose={viewer.close} />
      )}
    </>
  );
}
