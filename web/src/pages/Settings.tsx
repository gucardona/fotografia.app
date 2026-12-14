import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { useAction } from "../hooks/useAction";

/** Ajustes: who is signed in, and the way out. */
export function Settings() {
  const { user } = useApp();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const { run, busy, error } = useAction();

  async function signOut() {
    if (await run(() => api.post("/auth/logout"))) {
      qc.clear();
      navigate("/login", { replace: true });
    }
  }

  return (
    <>
      <PageBar title="Ajustes" />
      <p className="muted">{user.name} · {user.email}</p>
      {error && <p className="error" role="alert">{error}</p>}
      <button type="button" className="btn ghost" disabled={busy} onClick={() => void signOut()}>Sair</button>
    </>
  );
}
