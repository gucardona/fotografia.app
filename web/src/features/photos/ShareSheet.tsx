import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../../api/client";
import type { Share, ShareCreated } from "../../api/types";
import { useAction } from "../../hooks/useAction";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { Segmented } from "../../ui/Segmented";
import { Sheet } from "../../ui/Sheet";
import { Switch } from "../../ui/Switch";
import { useToast } from "../../ui/Toast";

export interface ShareTarget {
  type: Share["target_type"];
  id: number;
}

const DAY = 86_400_000;

/**
 * "Criar link": the options of a link, and then the link itself. The server keeps only a hash of the token, so the
 * address is on this screen once: the sheet says so and offers to copy it.
 */
export function ShareSheet({ open, onClose, target }: { open: boolean; onClose: () => void; target: ShareTarget }) {
  const [password, setPassword] = useState("");
  const [download, setDownload] = useState<Share["can_download"]>("none");
  const [strip, setStrip] = useState(true);
  const [days, setDays] = useState("0");
  const [link, setLink] = useState("");
  const { run, busy, error } = useAction();
  const qc = useQueryClient();
  const toast = useToast();
  useEffect(() => {
    if (open) { setPassword(""); setDownload("none"); setStrip(true); setDays("0"); setLink(""); }
  }, [open]);

  const create = (e: React.FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const made = await api.post<ShareCreated>("/shares", {
        target_type: target.type, target_id: target.id, password, can_download: download, strip_gps: strip,
        expires_at: days === "0" ? "" : new Date(Date.now() + Number(days) * DAY).toISOString(),
      });
      setLink(location.origin + made.path);
      void qc.invalidateQueries({ queryKey: ["shares"] });
    });
  };
  const copy = () => navigator.clipboard.writeText(link).then(() => toast("Link copiado"), () => toast("Não foi possível copiar. Selecione o link e copie."));

  return (
    <Sheet open={open} onClose={onClose} label="Criar link">
      <div className="sheet-head">
        <h2 className="sheet-title">{link ? "Link criado" : "Criar link"}</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>
      {link ? (
        <>
          <p className="muted"><strong>Copie agora, o link não aparece de novo.</strong> Só o administrador o vê aqui, uma vez; depois só é possível revogar e criar outro.</p>
          <div className="field-row">
            <label htmlFor="share-link" className="lr-label">Link</label>
            <input id="share-link" className="desc-input" readOnly value={link} onFocus={(e) => e.target.select()} data-autofocus />
          </div>
          <div className="actions">
            <button type="button" className="btn" onClick={() => void copy()}>Copiar link</button>
            <button type="button" className="btn ghost" onClick={onClose}>Concluir</button>
          </div>
        </>
      ) : (
        <form onSubmit={create}>
          <div className="field-row">
            <label htmlFor="share-password" className="lr-label">Senha</label>
            <input id="share-password" className="desc-input" type="password" autoComplete="new-password" placeholder="opcional, 6 ou mais" maxLength={72} value={password} onChange={(e) => setPassword(e.target.value)} data-autofocus />
          </div>
          <p className="muted">Quem pode baixar</p>
          <Segmented label="Quem pode baixar" value={download} onChange={setDownload}
            options={[{ value: "none", label: "Só ver" }, { value: "jpeg", label: "JPEG" }, { value: "original", label: "Original" }]} />
          <ListGroup className="share-gps">
            <ListRow label="Remover a localização dos downloads" trailing={<Switch checked={strip} onChange={setStrip} label="Remover a localização dos downloads" />} />
          </ListGroup>
          <p className="muted">Validade</p>
          <Segmented label="Validade" value={days} onChange={setDays}
            options={[{ value: "0", label: "Sem fim" }, { value: "1", label: "1 dia" }, { value: "7", label: "7 dias" }, { value: "30", label: "30 dias" }]} />
          {error && <p className="error" role="alert">{error}</p>}
          <div className="actions"><button type="submit" className="btn" disabled={busy}>Criar link</button></div>
        </form>
      )}
    </Sheet>
  );
}

/** A button that opens the sheet for one folder, album or photo. */
export function ShareButton({ target, className = "btn ghost" }: { target: ShareTarget; className?: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className={className} onClick={() => setOpen(true)}>Criar link</button>
      <ShareSheet open={open} onClose={() => setOpen(false)} target={target} />
    </>
  );
}
