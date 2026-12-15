import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../api/client";
import { useAlbums } from "../api/queries";
import type { Album } from "../api/types";
import { PageBar } from "../app/PageBar";
import { NameSheet } from "../features/albums/NameSheet";
import { Thumb } from "../features/photos/PhotoGrid";
import { ListGroup, ListRow } from "../ui/ListGroup";

/** The albums: free collections of photos from any folder. */
export function Albums() {
  const { data, isPending, isError } = useAlbums();
  const qc = useQueryClient();
  const [creating, setCreating] = useState(false);
  return (
    <>
      <PageBar title="Álbuns" />
      <div className="actions"><button type="button" className="btn" onClick={() => setCreating(true)}>Novo álbum</button></div>
      {isPending && <div className="skeleton" />}
      {isError && <p className="error" role="alert">Não foi possível carregar os álbuns.</p>}
      {data?.length === 0 && <div className="empty"><p>Nenhum álbum ainda. Crie um para juntar fotos de várias pastas.</p></div>}
      {!!data?.length && (
        <ListGroup>
          {data.map((a) => (
            <ListRow key={a.id} to={`/albuns/${a.id}`} label={a.name} value={a.count} chevron
              icon={a.cover_asset_id ? <Thumb asset={{ id: a.cover_asset_id, name: "" }} /> : undefined} />
          ))}
        </ListGroup>
      )}
      <NameSheet open={creating} onClose={() => setCreating(false)} title="Novo álbum" submit="Criar"
        onSave={async (name) => { await api.post<Album>("/albums", { name }); await qc.invalidateQueries({ queryKey: ["albums"] }); }} />
    </>
  );
}
