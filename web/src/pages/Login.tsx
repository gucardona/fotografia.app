import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { ApiError, api, generalError } from "../api/client";

export function Login() {
  const [password, setPassword] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [general, setGeneral] = useState("");
  const [busy, setBusy] = useState(false);
  const qc = useQueryClient();
  const navigate = useNavigate();

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErrors({});
    setGeneral("");
    setBusy(true);
    try {
      await api.post("/session", { password });
      qc.clear();
      navigate("/", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields);
        setGeneral(generalError(err, ["password"]));
      } else setGeneral("Sem conexão. Tente de novo.");
    } finally {
      setBusy(false);
    }
  }

  const error = (k: string) => errors[k] && <p className="error" role="alert">{errors[k]}</p>;
  /** One labelled row; the error of the field sits right under it. */
  const row = (id: string, label: string, input: React.ReactNode, key: string) => (
    <div className="auth-field">
      <div className="field-row"><label htmlFor={id} className="lr-label">{label}</label>{input}</div>
      {error(key)}
    </div>
  );

  return (
    <div className="auth">
      <form onSubmit={submit}>
        <h1>fotografia</h1>
        {row("password", "Senha", <input id="password" className="desc-input" type="password" placeholder="sua senha" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />, "password")}
        {general && <p className="error" role="alert">{general}</p>}
        <button type="submit" className="btn full" disabled={busy}>Entrar</button>
      </form>
    </div>
  );
}
