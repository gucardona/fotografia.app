import { useMemo, useState } from "react";
import { Navigate, Outlet } from "react-router";
import { isUnauthenticated } from "../api/client";
import { useEvents, useMe } from "../api/queries";
import { ErrorBoundary } from "../ui/ErrorBoundary";
import { ToastProvider } from "../ui/Toast";
import { Ctx, type AppCtx } from "./context";
import { Sidebar } from "./Sidebar";
import { TabBar } from "./TabBar";
import { UploadSheet } from "../features/upload/UploadSheet";

/** The signed-in frame: sidebar on a desktop, tab bar on a phone, and the screen between them. */
export function Shell() {
  const me = useMe();
  useEvents(!!me.data);
  const [uploading, setUploading] = useState(false);
  const ctx = useMemo<AppCtx | null>(() => (me.data ? { user: me.data.user } : null), [me.data]);

  if (isUnauthenticated(me.error)) return <Navigate to="/login" replace />;
  if (me.error) {
    return (
      <div className="main empty">
        <p>Não foi possível carregar seus dados. Confira a conexão e tente de novo.</p>
        <button type="button" className="btn" onClick={() => void me.refetch()}>Tentar de novo</button>
      </div>
    );
  }
  if (!ctx) return <div className="main"><div className="skeleton" /><div className="skeleton" style={{ width: "40%" }} /></div>;

  return (
    <ToastProvider>
      <Ctx.Provider value={ctx}>
        <div className="app">
          <Sidebar onUpload={() => setUploading(true)} />
          <main className="main"><ErrorBoundary><Outlet /></ErrorBoundary></main>
        </div>
        <TabBar onUpload={() => setUploading(true)} />
        <UploadSheet open={uploading} onClose={() => setUploading(false)} />
      </Ctx.Provider>
    </ToastProvider>
  );
}
