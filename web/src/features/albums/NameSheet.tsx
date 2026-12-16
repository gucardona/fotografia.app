import { useEffect, useState } from "react";
import { useAction } from "../../hooks/useAction";
import { Sheet } from "../../ui/Sheet";

/** A sheet with one field, the album's name, for creating and renaming. `onSave` throws on failure; the message shows in the sheet. */
export function NameSheet({ open, onClose, title, initial = "", submit, onSave }: {
  open: boolean;
  onClose: () => void;
  title: string;
  initial?: string;
  submit: string;
  onSave: (name: string) => Promise<unknown>;
}) {
  const [name, setName] = useState(initial);
  const { run, busy, error } = useAction();
  useEffect(() => { if (open) setName(initial); }, [open, initial]);
  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (await run(() => onSave(name))) onClose();
  }
  return (
    <Sheet open={open} onClose={onClose} label={title}>
      <div className="sheet-head">
        <h2 className="sheet-title">{title}</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>
      <form onSubmit={(e) => void save(e)}>
        <div className="field-row">
          <label htmlFor="album-name" className="lr-label">Nome</label>
          <input id="album-name" className="desc-input" aria-label="Nome do álbum" data-autofocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions"><button type="submit" className="btn" disabled={busy || !name.trim()}>{submit}</button></div>
      </form>
    </Sheet>
  );
}
