import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, api } from "../api/client";
import { useFullscreen } from "../lib/useFullscreen";
import { dayLabel, prettyFolder } from "../lib/format";

/** A photo or video of a shared link: the only things a visitor is told about it. */
interface VAsset {
  id: number;
  name: string;
  kind: "photo" | "video";
  width: number | null;
  height: number | null;
  /** The day, YYYY-MM-DD. */
  taken_at: string | null;
  download: boolean;
}

interface Meta {
  title: string;
  kind: "folder" | "album" | "asset";
  can_download: "none" | "jpeg" | "original";
  zip: boolean;
  assets: VAsset[];
}

type State = { is: "loading" } | { is: "locked" } | { is: "gone" } | { is: "error" } | { is: "ready"; meta: Meta };

/**
 * The page of a shared link, `/s/<token>`: no admin shell, no navigation, no session. Everything it asks goes to
 * /api/s/<token>, which answers the same "não está disponível" for a link that is unknown, ended or revoked.
 */
export function Visitor({ token }: { token: string }) {
  const [state, setState] = useState<State>({ is: "loading" });
  const load = useCallback(
    () =>
      api.get<Meta>(`/s/${token}`).then(
        (meta) => { document.title = meta.title; setState({ is: "ready", meta }); },
        (e) => setState({ is: e instanceof ApiError && e.status === 401 ? "locked" : e instanceof ApiError && e.status === 404 ? "gone" : "error" }),
      ),
    [token],
  );
  useEffect(() => { void load(); }, [load]);

  if (state.is === "loading") return <main className="visitor"><div className="skeleton" /></main>;
  if (state.is === "locked") return <Unlock token={token} onUnlocked={() => void load()} />;
  if (state.is !== "ready") {
    return (
      <main className="visitor">
        <div className="empty">
          <h1 className="page-title">{state.is === "gone" ? "Este link não está disponível" : "Não foi possível abrir o link"}</h1>
          {state.is === "error" && <button type="button" className="btn" onClick={() => void load()}>Tentar de novo</button>}
        </div>
      </main>
    );
  }
  return <Album token={token} meta={state.meta} />;
}

/** The password form of a protected link. Every refusal reads the same. */
function Unlock({ token, onUnlocked }: { token: string; onUnlocked: () => void }) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.post(`/s/${token}/unlock`, { password });
      onUnlocked();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Sem conexão. Tente de novo.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="visitor">
      <form className="visitor-lock" onSubmit={(e) => void submit(e)}>
        <h1 className="page-title">Este link é protegido por senha</h1>
        <div className="field-row">
          <label htmlFor="visitor-password" className="lr-label">Senha</label>
          <input id="visitor-password" className="desc-input" type="password" autoComplete="current-password" placeholder="senha do link" value={password} onChange={(e) => setPassword(e.target.value)} />
        </div>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" className="btn full" disabled={busy || !password}>Abrir</button>
      </form>
    </main>
  );
}

const url = (token: string, id: number, tail: string) => `/api/s/${token}/assets/${id}/${tail}`;

/** The photos of the link by day, the full screen viewer and the downloads its mode allows. */
function Album({ token, meta }: { token: string; meta: Meta }) {
  const [open, setOpen] = useState<number | null>(null);
  const days: { label: string; items: VAsset[] }[] = [];
  for (const a of meta.assets) {
    const label = dayLabel(a.taken_at);
    const last = days[days.length - 1];
    if (last?.label === label) last.items.push(a);
    else days.push({ label, items: [a] });
  }
  const title = meta.kind === "folder" ? prettyFolder(meta.title) : meta.title;
  const some = meta.assets.some((a) => !a.download);

  // the viewer owns one history entry, so Back closes it instead of leaving the page
  const show = (id: number) => { history.pushState({ viewer: true }, ""); setOpen(id); };
  const close = () => { if (history.state?.viewer) history.back(); else setOpen(null); };
  useEffect(() => {
    const onPop = () => setOpen(null);
    addEventListener("popstate", onPop);
    return () => removeEventListener("popstate", onPop);
  }, []);

  return (
    <main className="visitor">
      <header className="visitor-head">
        <div>
          <h1 className="page-title">{title}</h1>
          <p className="muted">{meta.assets.length === 1 ? "1 foto" : `${meta.assets.length} fotos`}</p>
        </div>
        {meta.zip && <a className="btn" href={`/api/s/${token}/zip`}>Baixar tudo (ZIP)</a>}
      </header>
      {meta.zip && some && <p className="muted">O ZIP leva só os arquivos que este link deixa baixar.</p>}
      {meta.assets.length === 0 && <div className="empty"><p>Nenhuma foto aqui.</p></div>}
      {days.map((d, n) => (
        <section key={d.label}>
          <h2 className="day" id={`day-${n}`}>{d.label}</h2>
          <ul className="tiles" aria-labelledby={`day-${n}`}>
            {d.items.map((a) => (
              <li key={a.id}>
                <button type="button" className="tile" aria-label={`Abrir ${a.name}${a.kind === "video" ? ", vídeo" : ""}`} onClick={() => show(a.id)}>
                  <img src={url(token, a.id, "thumb/small")} alt={a.name} loading="lazy" decoding="async" />
                  {a.kind === "video" && <span className="tile-mark" aria-hidden="true">▶</span>}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
      {open !== null && <Viewer token={token} assets={meta.assets} mode={meta.can_download} id={open} onSelect={setOpen} onClose={close} />}
    </main>
  );
}

/** One photo at full screen: previous, next, close, and the download when the link gives this file. */
function Viewer({ token, assets, mode, id, onSelect, onClose }: { token: string; assets: VAsset[]; mode: Meta["can_download"]; id: number; onSelect: (id: number) => void; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const fs = useFullscreen(stage, assets.find((x) => x.id === id)?.kind !== "video");
  const i = assets.findIndex((a) => a.id === id);
  const a = assets[i];
  const prev = assets[i - 1];
  const next = assets[i + 1];
  useEffect(() => {
    const dlg = ref.current;
    if (!dlg) return;
    if (!dlg.open) dlg.showModal();
    return () => { if (dlg.open) dlg.close(); };
  }, []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.metaKey || e.ctrlKey || e.shiftKey) return;
      if (e.key === "ArrowLeft" && prev) onSelect(prev.id);
      if (e.key === "ArrowRight" && next) onSelect(next.id);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [prev, next, onSelect]);
  if (!a) return null;
  return (
    <dialog ref={ref} className={fs.immersive ? "viewer bare immersive" : "viewer bare"} aria-label={a.name} onCancel={fs.onCancel} onClose={onClose}>
      {/* biome-ignore lint/a11y/useKeyWithClickEvents lint/a11y/noStaticElementInteractions: a mouse and touch shortcut; the button and the f key do the same */}
      <div ref={stage} className={a.kind !== "video" && fs.real ? "viewer-stage tappable" : "viewer-stage"} onClick={a.kind !== "video" && fs.real ? fs.onPhotoClick : undefined}>
        <button type="button" className="icon-btn viewer-close" aria-label="Fechar" onClick={() => ref.current?.close()}>✕</button>
        {a.kind !== "video" && fs.real && <button type="button" className="icon-btn viewer-full" aria-label={fs.on ? "Sair da tela cheia" : "Tela cheia"} aria-pressed={fs.on} onClick={fs.toggle}>⛶</button>}
        <button type="button" className="icon-btn viewer-nav prev" aria-label="Foto anterior" disabled={!prev} onClick={() => prev && onSelect(prev.id)}>‹</button>
        <img src={url(token, a.id, "thumb/large")} alt={a.name} />
        <button type="button" className="icon-btn viewer-nav next" aria-label="Próxima foto" disabled={!next} onClick={() => next && onSelect(next.id)}>›</button>
        {a.download && <a className="btn viewer-download" href={url(token, a.id, "download")}>{mode === "original" ? "Baixar original" : "Baixar JPEG"}</a>}
      </div>
    </dialog>
  );
}
