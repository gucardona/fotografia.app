import { Link, useParams, useSearchParams } from "react-router";
import { useFolderAssets, useFolders } from "../api/queries";
import type { FolderNode } from "../api/types";
import { PageBar } from "../app/PageBar";
import { PhotoGrid } from "../features/photos/PhotoGrid";
import { Viewer } from "../features/photos/Viewer";
import { prettyFolder } from "../lib/format";

const find = (list: FolderNode[] | undefined, id: number): FolderNode | undefined =>
  list?.reduce<FolderNode | undefined>((hit, f) => hit ?? (f.id === id ? f : find(f.children, id)), undefined);

/** One folder as a grid of everything in it and under it, by day. The open photo lives in the URL (?foto=) so Back closes it. */
export function Folder() {
  const id = Number(useParams().id);
  const folders = useFolders();
  const q = useFolderAssets(id);
  const [params, setParams] = useSearchParams();
  const assets = q.data?.pages.flatMap((p) => p.assets) ?? [];
  const open = Number(params.get("foto")) || null;
  const more = q.hasNextPage ? () => { if (!q.isFetchingNextPage) void q.fetchNextPage(); } : undefined;

  return (
    <>
      <PageBar title={prettyFolder(find(folders.data, id)?.name ?? "Pasta")} />
      <Link className="link" to="/">‹ Galeria</Link>
      {q.isPending && <div className="skeleton" />}
      {q.isError && <p className="error" role="alert">Não foi possível carregar as fotos.</p>}
      {q.data && assets.length === 0 && <div className="empty"><p>Nenhuma foto nesta pasta.</p></div>}
      <PhotoGrid assets={assets} onOpen={(photo) => setParams({ foto: String(photo) })} />
      {more && <div className="actions"><button type="button" className="btn ghost" disabled={q.isFetchingNextPage} onClick={more}>Carregar mais fotos</button></div>}
      {open && (
        <Viewer assets={assets} id={open} onMore={more} onSelect={(photo) => setParams({ foto: String(photo) }, { replace: true })} onClose={() => setParams({}, { replace: true })} />
      )}
    </>
  );
}
