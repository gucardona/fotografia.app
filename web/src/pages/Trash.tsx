import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useTrash } from "../api/queries";
import type { TrashItem } from "../api/types";
import { PageBar } from "../app/PageBar";
import { Thumb } from "../features/photos/PhotoGrid";
import { useAction } from "../hooks/useAction";
import { ConfirmButton } from "../ui/ConfirmButton";
import { useToast } from "../ui/Toast";

const left = (n: number) => (n <= 0 ? "Sai hoje" : n === 1 ? "Resta 1 dia" : `Restam ${n} dias`);

/** What was deleted in the last 30 days: restore, or delete for good right now (two steps). The daily job removes the rest. */
export function Trash() {
  const q = useTrash();
  const qc = useQueryClient();
  const toast = useToast();
  const { run, error } = useAction();
  const items = q.data?.pages.flatMap((p) => p.assets) ?? [];
  const done = (message: string) => { toast(message); void qc.invalidateQueries(); };
  const restore = (a: TrashItem) => run(async () => { await api.post(`/assets/${a.id}/restore`); done(`${a.name} restaurada`); });
  const purge = (a: TrashItem) => run(async () => { await api.del(`/trash/${a.id}`); done(`${a.name} excluída de vez`); });

  return (
    <>
      <PageBar title="Lixeira" />
      {q.isPending && <div className="skeleton" />}
      {q.isError && <p className="error" role="alert">Não foi possível carregar a lixeira.</p>}
      {q.data && items.length === 0 && <div className="empty"><p>A Lixeira está vazia. As fotos excluídas ficam aqui por 30 dias.</p></div>}
      {error && <p className="error" role="alert">{error}</p>}
      {items.length > 0 && (
        <ul className="trash-list" aria-label="Fotos na lixeira">
          {items.map((a) => (
            <li className="trash-item" key={a.id}>
              <Thumb asset={a} trashed />
              <div className="trash-info">
                <div className="up-name">{a.name}</div>
                <div className="up-state muted">{left(a.days_left)}</div>
                <div className="up-actions">
                  <button type="button" className="btn-text" aria-label={`Restaurar ${a.name}`} onClick={() => void restore(a)}>Restaurar</button>
                  <ConfirmButton label="Excluir agora" confirmLabel="Confirmar exclusão" ariaLabel={`Excluir ${a.name} agora`} confirmAriaLabel={`Confirmar exclusão de ${a.name}`}
                    className="btn-text danger-text" onConfirm={() => void purge(a)} />
                </div>
              </div>
            </li>
          ))}
        </ul>
      )}
      {q.hasNextPage && <div className="actions"><button type="button" className="btn ghost" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>Carregar mais</button></div>}
    </>
  );
}
