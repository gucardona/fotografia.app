import { createContext, useContext } from "react";
import type { User } from "../api/types";

export interface AppCtx {
  user: User;
}

export const Ctx = createContext<AppCtx | null>(null);

export function useApp() {
  const c = useContext(Ctx);
  if (!c) throw new Error("useApp used outside the Shell");
  return c;
}
