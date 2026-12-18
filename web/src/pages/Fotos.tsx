import { useState } from "react";
import { useSearchParams } from "react-router";
import { useAllAssets, useFacets } from "../api/queries";
import { PageBar } from "../app/PageBar";
import { Filters, type FilterValues } from "../features/photos/Filters";
import { EditedTabs, useEditedTab } from "../features/photos/EditedTabs";
import { PhotoGrid } from "../features/photos/PhotoGrid";
import { Viewer } from "../features/photos/Viewer";
import { useMediaQuery } from "../hooks/useMediaQuery";
import { useViewerParam } from "../hooks/useViewerParam";
import { Sheet } from "../ui/Sheet";

const _keys = ["from", "to", "camera", "lens", "rating_min", "label", "kind", "favorite"] as const;

/** Every photo in one timeline, newest day first, with filters that live in the URL (reload and share keep them). */
export function Fotos() {
  const [params, setParams] = useSearchParams();
  const viewer = useViewerParam();
  const phone = useMediaQuery("(max-width: 899px)");
  const [sheet, setSheet] = useState(false);
  const facets = useFacets();
  const filters = new URLSearchParams(_keys.flatMap((k) => (params.get(k) ? [[k, params.get(k) as string]] : []))).toString();
  const tab = useEditedTab(filters);
  const q = useAllAssets(filters, tab.edited);
  const value: FilterValues = {
    from: params.get("from") ?? "", to: params.get("to") ?? "", camera: params.get("camera") ?? "", lens: params.get("lens") ?? "",
    rating_min: params.get("rating_min") ?? "", label: params.get("label") ?? "",
    kind: params.get("kind") === "photo" || params.get("kind") === "video" ? (params.get("kind") as "photo" | "video") : "", favorite: params.get("favorite") === "1",
  };
  const set = (patch: Partial<FilterValues>) =>
    setParams((p) => {
      const next = new URLSearchParams(p);
      for (const [k, v] of Object.entries(patch)) {
        if (v === "" || v === false) next.delete(k);
        else next.set(k, v === true ? "1" : v);
      }
      return next;
    }, { replace: true });
  const any = filters !== "";
  const clear = () => setParams((p) => { const next = new URLSearchParams(p); for (const k of _keys) next.delete(k); return next; }, { replace: true });
  const assets = q.data?.pages.flatMap((p) => p.assets) ?? [];
  const more = q.hasNextPage ? () => { if (!q.isFetchingNextPage) void q.fetchNextPage(); } : undefined;
  const fields = <Filters value={value} onChange={set} facets={facets.data} any={any} onClear={clear} />;

  return (
    <>
      <PageBar title="Fotos" />
      {phone ? (
        <>
          <div className="actions"><button type="button" className="btn ghost" onClick={() => setSheet(true)}>Filtros</button></div>
          <Sheet open={sheet} onClose={() => setSheet(false)} label="Filtros">
            <div className="sheet-head">
              <h2 className="sheet-title">Filtros</h2>
              <button type="button" className="icon-btn" aria-label="Fechar" onClick={() => setSheet(false)}>✕</button>
            </div>
            {fields}
          </Sheet>
        </>
      ) : fields}
      <EditedTabs counts={q.data?.pages[0]?.counts} tab={tab} />
      {q.isPending && <div className="skeleton" />}
      {q.isError && <p className="error" role="alert">Não foi possível carregar as fotos.</p>}
      {q.data && assets.length === 0 && (
        <div className="empty"><p>{any ? "Nenhuma foto com esses filtros." : tab.tab !== "todas" ? "Nenhuma foto nesta aba." : "Nenhuma foto ainda. Envie fotos ou indexe o armazenamento em Ajustes."}</p></div>
      )}
      <PhotoGrid assets={assets} onOpen={viewer.show} />
      {more && <div className="actions"><button type="button" className="btn ghost" disabled={q.isFetchingNextPage} onClick={more}>Carregar mais fotos</button></div>}
      {viewer.open && (
        <Viewer assets={assets} loaded={q.isSuccess && !q.hasNextPage} id={viewer.open} onMore={more} onSelect={viewer.select} onClose={viewer.close} />
      )}
    </>
  );
}
