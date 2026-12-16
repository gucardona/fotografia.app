import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import type { IndexResult, SettingsStatus } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { useAction } from "../hooks/useAction";

const n = (v: number, one: string, many: string) => `${v} ${v === 1 ? one : many}`;
const summary = (r: IndexResult) =>
  [n(r.added, "novo", "novos"), n(r.changed, "alterado", "alterados"), n(r.hidden, "oculto", "ocultos"), n(r.moved, "movido", "movidos"), n(r.duplicates, "duplicado", "duplicados"), n(r.failed, "falha", "falhas")].join(" · ");

/** Ajustes: the storage status, "Indexar agora", who is signed in, and the way out. */
export function Settings() {
  const { user } = useApp();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const [result, setResult] = useState<IndexResult | null>(null);
  const status = useQuery({ queryKey: ["settings-status"], queryFn: () => api.get<SettingsStatus>("/settings/status") });

  async function signOut() {
    if (await run(() => api.del("/session"))) {
      qc.clear();
      navigate("/login", { replace: true });
    }
  }

  async function index() {
    setResult(null);
    if (await run(async () => setResult(await api.post<IndexResult>("/index")))) void qc.invalidateQueries();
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
          <button type="button" className="btn" disabled={busy || !s.bucket} onClick={() => void index()}>Indexar agora</button>
          <p role="status">{result ? summary(result) : ""}</p>
        </section>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      <button type="button" className="btn ghost" disabled={busy} onClick={() => void signOut()}>Sair</button>
    </>
  );
}
