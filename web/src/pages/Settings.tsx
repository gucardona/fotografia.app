import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import type { AutoIndex, IndexProgress, IndexResult, SettingsStatus } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { errorMessage, useAction } from "../hooks/useAction";
import { useToast } from "../ui/Toast";

const n = (v: number, one: string, many: string) => `${v} ${v === 1 ? one : many}`;
const summary = (r: IndexResult) =>
  [n(r.added, "novo", "novos"), n(r.changed, "alterado", "alterados"), n(r.hidden, "oculto", "ocultos"), n(r.moved, "movido", "movidos"), n(r.duplicates, "duplicado", "duplicados"), n(r.failed, "falha", "falhas")].join(" · ");

const _num = new Intl.NumberFormat("pt-BR");
const _gb = new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
const pct = (done: number, total: number) => (total ? Math.round((done / total) * 100) : 100);

/** "faltam cerca de 35 min", or "calculando o tempo…" until the phase has run 10 s and is 1% done. */
function remaining(seconds: number, done: number, total: number) {
  if (seconds < 10 || !total || done / total < 0.01) return "calculando o tempo…";
  const min = Math.round(((seconds * (total - done)) / done) / 60);
  if (min < 1) return "faltam menos de 1 min";
  if (min < 60) return `faltam cerca de ${min} min`;
  return `faltam cerca de ${Math.floor(min / 60)} h${min % 60 ? ` ${min % 60} min` : ""}`;
}

const _modes = [["off", "Desligada"], ["hourly", "A cada hora"], ["every6h", "A cada 6 horas"], ["daily", "Uma vez por dia"]] as const;
const _hours = Array.from({ length: 24 }, (_, h) => h);

/** "17 de dezembro, 03:04", in the browser's clock. */
const lastRun = (iso: string) => {
  const d = new Date(iso);
  return `${d.toLocaleDateString("pt-BR", { day: "numeric", month: "long" })}, ${d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })}`;
};

const _active = ["listing", "reading", "thumbnails"];

/** The lines of the status: one, or two while reading with thumbnails already made. */
function progressLines(p: IndexProgress | undefined): string[] {
  switch (p?.phase) {
    case "reading": {
      // the percentage follows the bytes, like the estimate; objects only when there are no bytes (empty files)
      const pc = p.bytes_total ? pct(p.bytes_done, p.bytes_total) : pct(p.objects_done, p.objects_total);
      const line = `Lendo arquivos: ${_num.format(p.objects_done)} de ${_num.format(p.objects_total)} · ${_gb.format(p.bytes_done / 1e9)} de ${_gb.format(p.bytes_total / 1e9)} GB (${pc}%) · ${remaining(p.phase_seconds, p.bytes_done, p.bytes_total)}`;
      return p.thumbs_done > 0 ? [line, `Miniaturas: ${_num.format(p.thumbs_done)} prontas`] : [line];
    }
    default:
      return [progressText(p)];
  }
}

function progressText(p: IndexProgress | undefined) {
  switch (p?.phase) {
    case "listing":
      return "Listando o armazenamento…";
    case "thumbnails":
      return `Miniaturas: ${_num.format(p.thumbs_done)} de ${_num.format(p.thumbs_total)} (${pct(p.thumbs_done, p.thumbs_total)}%) · ${remaining(p.phase_seconds, p.thumbs_done, p.thumbs_total)}`;
    case "done":
      return p.result ? summary(p.result) : "";
    case "failed":
      return p.error ?? "A indexação falhou.";
    default:
      return "";
  }
}

/** Ajustes: the storage status, "Indexar agora", who is signed in, and the way out. */
export function Settings() {
  const { user } = useApp();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const status = useQuery({ queryKey: ["settings-status"], queryFn: () => api.get<SettingsStatus>("/settings/status") });
  // The run belongs to the server: poll while it is active, also after leaving this page and coming back.
  const progress = useQuery({
    queryKey: ["index-progress"],
    queryFn: () => api.get<IndexProgress>("/index"),
    refetchInterval: (q) => (_active.includes(q.state.data?.phase ?? "") ? 2000 : false),
  });
  const toast = useToast();
  const auto = useQuery({ queryKey: ["auto-index"], queryFn: () => api.get<AutoIndex>("/settings/auto-index") });
  async function saveAuto(next: Pick<AutoIndex, "mode" | "hour">) {
    try {
      qc.setQueryData(["auto-index"], await api.put<AutoIndex>("/settings/auto-index", next));
      toast("Ajuste salvo");
    } catch (e) {
      toast(errorMessage(e));
    }
  }
  const phase = progress.data?.phase;
  const running = _active.includes(phase ?? "");
  useEffect(() => {
    if (phase === "done") void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "index-progress" }); // the counts and grids changed
  }, [phase, qc]);

  async function signOut() {
    if (await run(() => api.del("/session"))) {
      qc.clear();
      navigate("/login", { replace: true });
    }
  }

  async function index() {
    await run(async () => qc.setQueryData(["index-progress"], await api.post<IndexProgress>("/index")));
  }

  const s = status.data;
  return (
    <>
      <PageBar title="Ajustes" />
      <p className="muted">{user.name}</p>
      {status.isPending && <div className="skeleton" />}
      {status.isError && <p className="error" role="alert">Não foi possível carregar o estado do armazenamento.</p>}
      {s && (
        <section className="list-group" aria-label="Armazenamento">
          <p><strong>{s.bucket ? "Armazenamento configurado" : "Armazenamento não configurado"}</strong></p>
          <ul aria-label="Biblioteca" className="muted">
            <li>Pastas: <span>{s.folders}</span></li>
            <li>Fotos: <span>{s.assets}</span></li>
            <li>Na lixeira: <span>{s.trashed}</span></li>
            <li>Envios em andamento: <span>{s.open_uploads}</span></li>
          </ul>
          <p className="muted">Chave do B2 e regra de CORS (sem ela, os envios falham com "não devolveu o ETag"): docs/ops/b2-setup.md.</p>
          <button type="button" className="btn" disabled={busy || running || !s.bucket} onClick={() => void index()}>{running ? "Indexando…" : "Indexar agora"}</button>
          <div role="status">{progressLines(progress.data).map((l) => <p key={l}>{l}</p>)}</div>
          {auto.data && (
            <>
              <div className="field-row">
                <label htmlFor="auto-index">Indexação automática</label>
                <select id="auto-index" value={auto.data.mode} onChange={(e) => void saveAuto({ mode: e.target.value as AutoIndex["mode"], hour: auto.data.hour })}>
                  {_modes.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
                </select>
                {auto.data.mode === "daily" && (
                  <>
                    <label htmlFor="auto-index-hour">às</label>
                    <select id="auto-index-hour" value={auto.data.hour} onChange={(e) => void saveAuto({ mode: auto.data.mode, hour: Number(e.target.value) })}>
                      {_hours.map((h) => <option key={h} value={h}>{String(h).padStart(2, "0")}:00</option>)}
                    </select>
                  </>
                )}
              </div>
              <p className="muted">{auto.data.last_run ? `Última indexação automática: ${lastRun(auto.data.last_run)}` : "Ainda não rodou"}</p>
            </>
          )}
        </section>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      <button type="button" className="btn ghost" disabled={busy} onClick={() => void signOut()}>Sair</button>
    </>
  );
}
