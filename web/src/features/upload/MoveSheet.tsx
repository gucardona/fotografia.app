import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../../api/client";
import type { MoveJob } from "../../api/types";
import { errorMessage, useAction } from "../../hooks/useAction";
import { Sheet } from "../../ui/Sheet";
import { Switch } from "../../ui/Switch";
import { useToast } from "../../ui/Toast";
import { type Fields, fieldsFromKey, levelsOf, movePath } from "./upload";

/**
 * The sheet that moves or renames a folder: the same date, event and place fields as the upload sheet, filled with the
 * folder's own. Sending it starts a background job (the files are copied in the bucket); this component follows the
 * job and says how it ended, while the folder shows "movendo…" until then.
 */
export function MoveSheet({ open, onClose, folder }: { open: boolean; onClose: () => void; folder: { id: number; path: string } }) {
  const qc = useQueryClient();
  const toast = useToast();
  const levels = levelsOf(folder.path);
  const [fields, setFields] = useState<Fields | null>(null);
  const [job, setJob] = useState(0);
  const { run, busy, error } = useAction();
  useEffect(() => { if (open) setFields(fieldsFromKey(`${folder.path}/x`)); }, [open, folder.path]);

  useEffect(() => {
    if (!job) return;
    const t = setInterval(async () => {
      try {
        const j = await api.get<MoveJob>(`/move-jobs/${job}`);
        if (j.status === "queued" || j.status === "running") return;
        setJob(0);
        toast(j.status === "done" ? "Pasta movida" : `Não foi possível mover a pasta: ${j.error}`);
        void qc.invalidateQueries();
      } catch (e) {
        setJob(0);
        toast(errorMessage(e));
      }
    }, 1000);
    return () => clearInterval(t);
  }, [job, qc, toast]);

  if (!fields) return <Sheet open={false} onClose={onClose} label="Mover pasta">{null}</Sheet>;
  const set = (p: Partial<Fields>) => setFields({ ...fields, ...p });
  const ready = fields.event.trim() && fields.date && (!levels.day || fields.place.trim());

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    const ok = await run(async () => {
      const { job_id } = await api.post<{ job_id: number }>(`/folders/${folder.id}/move`, { newPath: movePath(fields as Fields, levels) });
      setJob(job_id);
      void qc.invalidateQueries({ queryKey: ["folders"] });
    });
    if (ok) onClose();
  }

  return (
    <Sheet open={open} onClose={onClose} label="Mover pasta">
      <div className="sheet-head">
        <h2 className="sheet-title">Mover ou renomear pasta</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>
      <form onSubmit={(e) => void submit(e)}>
        <div className="field-row">
          <label htmlFor="mv-date" className="lr-label">{levels.day ? "Data" : "Mês"}</label>
          <input id="mv-date" type={levels.day ? "date" : "month"} className="desc-input" value={levels.day ? fields.date : fields.date.slice(0, 7)} onChange={(e) => set({ date: levels.day ? e.target.value : `${e.target.value}-01` })} />
        </div>
        <div className="field-row">
          <label htmlFor="mv-event" className="lr-label">Evento</label>
          <input id="mv-event" className="desc-input" maxLength={80} data-autofocus value={fields.event} onChange={(e) => set({ event: e.target.value })} />
        </div>
        {levels.day && (
          <>
            <div className="field-row">
              <label htmlFor="mv-place" className="lr-label">Local</label>
              <input id="mv-place" className="desc-input" maxLength={80} value={fields.place} onChange={(e) => set({ place: e.target.value })} />
            </div>
            <div className="field-row">
              <span className="lr-label">Não sei o dia</span>
              <Switch label="Não sei o dia" checked={fields.unknownDay} onChange={(unknownDay) => set({ unknownDay })} />
            </div>
          </>
        )}
        <p className="muted">Os arquivos são copiados para o novo lugar e só depois os antigos são apagados. Pode demorar.</p>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions"><button type="submit" className="btn" disabled={busy || !ready}>Mover</button></div>
      </form>
    </Sheet>
  );
}
