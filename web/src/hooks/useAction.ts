import { useState } from "react";
import { ApiError } from "../api/client";

/** What to tell the person when a call fails. */
export const errorMessage = (e: unknown) => (e instanceof ApiError ? (Object.values(e.fields)[0] ?? e.message) : "Sem conexão. Tente de novo.");

/** Runs a write against the API: tracks "busy" and surfaces the error. Resolves to whether the call worked. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function run(fn: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await fn();
      return true;
    } catch (e) {
      setError(errorMessage(e));
      return false;
    } finally {
      setBusy(false);
    }
  }
  return { run, busy, error };
}
