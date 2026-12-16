import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useShares } from "../api/queries";
import type { Share } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useAction } from "../hooks/useAction";
import { prettyFolder } from "../lib/format";
import { ConfirmButton } from "../ui/ConfirmButton";
import { ListGroup, ListRow } from "../ui/ListGroup";

const KIND = { folder: "Pasta", album: "Álbum", asset: "Foto" };
const DOWNLOAD = { none: "Só ver", jpeg: "JPEG", original: "Original" };
const day = (iso: string) => new Date(iso).toLocaleDateString("pt-BR", { day: "numeric", month: "short", year: "numeric" });

/** What a link is, in a line: its kind, protection, download mode and when it ends. */
function summary(s: Share): string {
  const state = s.revoked_at ? "Revogado" : s.expires_at && new Date(s.expires_at) <= new Date() ? "Expirado" : s.expires_at ? `Expira em ${day(s.expires_at)}` : "";
  return [KIND[s.target_type], s.has_password && "Senha", DOWNLOAD[s.can_download], s.can_download !== "none" && s.strip_gps && "Sem localização", state].filter(Boolean).join(" · ");
}

/** The links made so far. A link's address is not here: it was shown once, when it was created. */
export function Links() {
  const { data, isPending, isError } = useShares();
  const qc = useQueryClient();
  const { run, error } = useAction();
  const revoke = (id: number) => run(async () => {
    await api.del(`/shares/${id}`);
    await qc.invalidateQueries({ queryKey: ["shares"] });
  });
  const name = (s: Share) => (s.target_name ? (s.target_type === "folder" ? prettyFolder(s.target_name) : s.target_name) : "Item removido");
  return (
    <>
      <PageBar title="Links" />
      <p className="muted">Crie um link em uma pasta, em um álbum ou ao abrir uma foto. O endereço aparece uma única vez, na hora de criar.</p>
      {isPending && <div className="skeleton" />}
      {isError && <p className="error" role="alert">Não foi possível carregar os links.</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {data?.length === 0 && <div className="empty"><p>Nenhum link ainda.</p></div>}
      {!!data?.length && (
        <ListGroup>
          {data.map((s) => (
            <ListRow key={s.id} label={<>{name(s)}<span className="muted link-meta">{summary(s)}</span></>}
              trailing={s.revoked_at ? undefined : (
                <ConfirmButton label="Revogar" confirmLabel="Confirmar revogação" ariaLabel={`Revogar o link de ${name(s)}`} confirmAriaLabel={`Confirmar a revogação do link de ${name(s)}`}
                  className="btn-text danger-text" onConfirm={() => void revoke(s.id)} />
              )} />
          ))}
        </ListGroup>
      )}
    </>
  );
}
