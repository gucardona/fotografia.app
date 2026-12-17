import { useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { api } from "../../api/client";
import { useOpenUploads } from "../../api/queries";
import { errorMessage } from "../../hooks/useAction";
import { Segmented } from "../../ui/Segmented";
import { Sheet } from "../../ui/Sheet";
import { Switch } from "../../ui/Switch";
import { shotDate } from "./exif";
import { Canceled, Control, type Fields, fieldsFromKey, folderBody, sendFile } from "./upload";

type Status = "waiting" | "hashing" | "sending" | "paused" | "done" | "exists" | "trashed" | "error";

interface Item {
  key: number;
  file: File;
  ctl: Control;
  status: Status;
  progress: number;
  error?: string;
  uploadId?: number;
  fields?: Fields; // the form as it was when the person pressed "Enviar"
}

const localDay = (ms: number) => {
  const d = new Date(ms);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const size = (n: number) => (n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : n >= 1e6 ? `${Math.round(n / 1e6)} MB` : `${Math.max(1, Math.round(n / 1e3))} KB`);
const pct = (p: number) => `${Math.floor(p * 100)}%`;

function label(i: Item): string {
  switch (i.status) {
    case "waiting": return "Aguardando";
    case "hashing": return `Verificando ${pct(i.progress)}`;
    case "sending": return `Enviando ${pct(i.progress)}`;
    case "paused": return `Pausado em ${pct(i.progress)}`;
    case "done": return "Enviado";
    case "exists": return "Já existe";
    case "trashed": return "Já existe, está na Lixeira";
    case "error": return i.error ?? "Não foi possível enviar";
  }
}

/** The "+" sheet: where the photos go (date, event, place), the files, and each file's progress. Its state lives in the always-mounted outer component, so closing the sheet does not stop a sending. */
export function UploadSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const seq = useRef(0);
  const running = useRef(false);
  const [items, setItems] = useState<Item[]>([]);
  const itemsRef = useRef(items); // the loop in run() reads it between renders, so every change goes through update
  const update = (fn: (all: Item[]) => Item[]) => {
    itemsRef.current = fn(itemsRef.current);
    setItems(itemsRef.current);
  };
  const [fields, setFields] = useState<Fields>({ date: localDay(Date.now()), unknownDay: false, event: "", place: "", sub: "auto" });
  const dateTouched = useRef(false);
  const open$ = useOpenUploads(open);

  const patch = (key: number, p: Partial<Item>) => update((all) => all.map((i) => (i.key === key ? { ...i, ...p } : i)));
  const set = (p: Partial<Fields>) => setFields((f) => ({ ...f, ...p }));

  async function pick(files: FileList | null) {
    if (!files?.length) return;
    const picked = [...files].map((file) => ({ key: ++seq.current, file, ctl: new Control(), status: "waiting" as Status, progress: 0 }));
    update((all) => [...all, ...picked]);
    if (!dateTouched.current) {
      const first = picked[0].file;
      const d = (await shotDate(first)) ?? localDay(first.lastModified);
      if (!dateTouched.current) set({ date: d });
    }
    if (input.current) input.current.value = ""; // the same file can be picked again
  }

  async function run() {
    if (running.current) return;
    running.current = true;
    try {
      for (let next = itemsRef.current.find((i) => i.status === "waiting" && i.fields); next; next = itemsRef.current.find((i) => i.status === "waiting" && i.fields)) {
        const { key, file, ctl } = next;
        try {
          const out = await sendFile(file, folderBody(next.fields as Fields, file.name), ctl, {
            state: (status) => patch(key, { status }),
            progress: (progress) => patch(key, { progress }),
            uploadId: (uploadId) => patch(key, { uploadId }),
          });
          patch(key, { status: out.kind, progress: 1 });
          if (out.kind === "done") void qc.invalidateQueries();
        } catch (e) {
          if (e instanceof Canceled) update((all) => all.filter((i) => i.key !== key));
          else patch(key, { status: "error", error: errorMessage(e) });
        }
        void qc.invalidateQueries({ queryKey: ["uploads"] });
      }
    } finally {
      running.current = false;
    }
  }

  function send() {
    update((all) => all.map((i) => (i.status === "waiting" && !i.fields ? { ...i, fields } : i)));
    void run();
  }

  function retry(i: Item) {
    patch(i.key, { status: "waiting", error: undefined, progress: 0, ctl: new Control() });
    void run();
  }

  function pause(i: Item) {
    i.ctl.pause();
    patch(i.key, { status: "paused" });
  }
  function resume(i: Item) {
    i.ctl.resume();
    patch(i.key, { status: "sending" });
  }
  function cancel(i: Item) {
    if (i.status === "waiting" || i.status === "error") {
      update((all) => all.filter((x) => x.key !== i.key));
      if (i.uploadId && i.status === "error") void api.del(`/uploads/${i.uploadId}`).then(() => qc.invalidateQueries({ queryKey: ["uploads"] })).catch(() => {});
    } else i.ctl.cancel();
  }

  const active = new Set(items.filter((i) => i.status === "sending" || i.status === "paused" || i.status === "hashing").map((i) => i.uploadId));
  const pending = (open$.data ?? []).filter((u) => !active.has(u.id));
  const waiting = items.filter((i) => i.status === "waiting").length;
  const isPreset = (i: Item) => /\.xmp$/i.test(i.file.name);
  const hasPreset = items.some((i) => i.status === "waiting" && isPreset(i));
  const needsEvent = items.some((i) => i.status === "waiting" && !isPreset(i)); // presets go to _presets, whatever the form says
  const sending = items.some((i) => ["hashing", "sending", "paused"].includes(i.status));

  return (
    <Sheet open={open} onClose={onClose} label="Enviar fotos">
      <div className="sheet-head">
        <h2 className="sheet-title">Enviar fotos</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>

      {pending.length > 0 && (
        <section aria-label="Envios em andamento">
          <h3 className="section-title">Envios em andamento</h3>
          {pending.map((u) => (
            <div className="up-item" key={u.id}>
              <div className="up-name">{u.name}</div>
              <div className="up-state muted">{size(u.size)}, parado. Escolha o mesmo arquivo para continuar.</div>
              <div className="up-actions">
                <button type="button" className="btn-text" aria-label={`Continuar ${u.name}`} onClick={() => { const f = fieldsFromKey(u.key); if (f) { dateTouched.current = true; setFields(f); } input.current?.click(); }}>Continuar</button>
                <button type="button" className="btn-text" aria-label={`Descartar ${u.name}`} onClick={() => void api.del(`/uploads/${u.id}`).finally(() => qc.invalidateQueries({ queryKey: ["uploads"] }))}>Descartar</button>
              </div>
            </div>
          ))}
        </section>
      )}

      <div className="field-row">
        <label htmlFor="up-date" className="lr-label">Data</label>
        <input id="up-date" type="date" className="desc-input" value={fields.date} onChange={(e) => { dateTouched.current = true; set({ date: e.target.value }); }} />
      </div>
      <div className="field-row">
        <label htmlFor="up-event" className="lr-label">Evento</label>
        <input id="up-event" className="desc-input" placeholder="Serra Catarinense" maxLength={80} data-autofocus value={fields.event} onChange={(e) => set({ event: e.target.value })} />
      </div>
      <div className="field-row">
        <label htmlFor="up-place" className="lr-label">Local</label>
        <input id="up-place" className="desc-input" placeholder="Opcional" maxLength={80} value={fields.place} onChange={(e) => set({ place: e.target.value })} />
      </div>
      <div className="field-row">
        <span className="lr-label">Não sei o dia</span>
        <Switch label="Não sei o dia" checked={fields.unknownDay} onChange={(unknownDay) => set({ unknownDay })} />
      </div>
      <Segmented label="Pasta" value={fields.sub} onChange={(sub) => set({ sub })} options={[{ value: "auto", label: "Automática" }, { value: "1-Originals", label: "Originais" }, { value: "2-Exports", label: "Exportações" }, { value: "3-Videos", label: "Vídeos" }]} />

      {hasPreset && <p className="muted">Predefinições (.xmp) vão para a pasta _presets, sem evento nem data.</p>}
      <div className="actions">
        <button type="button" className="btn ghost" onClick={() => input.current?.click()}>Escolher arquivos</button>
        <input ref={input} type="file" multiple hidden aria-label="Arquivos" accept=".arw,.jpg,.jpeg,.heic,.png,.mp4,.mov,.xmp" onChange={(e) => void pick(e.target.files)} />
      </div>

      {items.length > 0 && (
        <ul className="up-list" aria-label="Fila de envio">
          {items.map((i) => (
            <li className="up-item" key={i.key}>
              <div className="up-name">{i.file.name} <span className="muted">{size(i.file.size)}</span></div>
              {["hashing", "sending", "paused"].includes(i.status) && <progress max={1} value={i.progress} aria-label={`Progresso de ${i.file.name}`} />}
              <div className={i.status === "error" ? "up-state error" : "up-state muted"} role={i.status === "error" ? "alert" : "status"}>{label(i)}</div>
              <div className="up-actions">
                {i.status === "sending" && <button type="button" className="btn-text" aria-label={`Pausar ${i.file.name}`} onClick={() => pause(i)}>Pausar</button>}
                {i.status === "paused" && <button type="button" className="btn-text" aria-label={`Continuar ${i.file.name}`} onClick={() => resume(i)}>Continuar</button>}
                {i.status === "error" && <button type="button" className="btn-text" aria-label={`Tentar de novo ${i.file.name}`} onClick={() => retry(i)}>Tentar de novo</button>}
                {["waiting", "hashing", "sending", "paused", "error"].includes(i.status) && <button type="button" className="btn-text" aria-label={`Cancelar ${i.file.name}`} onClick={() => cancel(i)}>Cancelar</button>}
              </div>
            </li>
          ))}
        </ul>
      )}

      <div className="actions">
        <button type="button" className="btn" disabled={waiting === 0 || sending || (needsEvent && !fields.event.trim()) || !fields.date} onClick={send}>
          {waiting > 1 ? `Enviar ${waiting} arquivos` : "Enviar"}
        </button>
      </div>
    </Sheet>
  );
}
