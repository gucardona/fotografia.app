import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { api } from "../api/client";
import { useAlbumAssets, useAlbums } from "../api/queries";
import { PageBar } from "../app/PageBar";
import { NameSheet } from "../features/albums/NameSheet";
import { ShareButton } from "../features/photos/ShareSheet";
import { PhotoGrid } from "../features/photos/PhotoGrid";
import { Viewer } from "../features/photos/Viewer";
import { useViewerParam } from "../hooks/useViewerParam";
import { useAction } from "../hooks/useAction";
import { ConfirmButton } from "../ui/ConfirmButton";

/** One album: its photos by day, a rename and a two-step delete. Deleting an album never touches the photos. */
export function Album() {
  const id = Number(useParams().id);
  const album = useAlbums().data?.find((a) => a.id === id);
  const q = useAlbumAssets(id);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const viewer = useViewerParam();
  const [renaming, setRenaming] = useState(false);
  const { run, error } = useAction();
  const assets = q.data?.assets ?? [];

  const remove = () => run(async () => {
    await api.del(`/albums/${id}`);
    await qc.invalidateQueries({ queryKey: ["albums"] });
    navigate("/albuns", { replace: true });
  });

  return (
    <>
      <PageBar title={album?.name ?? "Álbum"} />
      <Link className="link" to="/albuns">‹ Álbuns</Link>
      {q.isError && <p className="error" role="alert">Não foi possível carregar o álbum.</p>}
      {q.data && assets.length === 0 && <div className="empty"><p>Este álbum está vazio. Abra uma foto e use "Adicionar a um álbum".</p></div>}
      <PhotoGrid assets={assets} onOpen={viewer.show} />
      <div className="actions">
        <ShareButton target={{ type: "album", id }} />
        <button type="button" className="btn ghost" onClick={() => setRenaming(true)}>Renomear</button>
        <ConfirmButton label="Excluir álbum" confirmLabel="Confirmar exclusão" className="btn danger" onConfirm={() => void remove()} />
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      <NameSheet open={renaming} onClose={() => setRenaming(false)} title="Renomear álbum" initial={album?.name} submit="Salvar"
        onSave={async (name) => { await api.patch(`/albums/${id}`, { name }); await qc.invalidateQueries({ queryKey: ["albums"] }); }} />
      {viewer.open && <Viewer assets={assets} loaded={q.isSuccess} id={viewer.open} onSelect={viewer.select} onClose={viewer.close} />}
    </>
  );
}
