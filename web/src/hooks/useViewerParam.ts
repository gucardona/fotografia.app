import { useLocation, useNavigate, useSearchParams } from "react-router";

/** The query string with one key set, or removed for null; the others (a page's filters) stay. */
function withParam(p: URLSearchParams, key: string, value: string | null) {
  const next = new URLSearchParams(p);
  if (value === null) next.delete(key);
  else next.set(key, value);
  return next;
}

/**
 * The open photo lives in the URL (?foto=) so Back closes the viewer. Opening pushes one history entry and marks it;
 * closing a marked one goes Back, so it leaves nothing behind, while closing a deep link replaces the entry instead of
 * leaving the app. Moving between photos replaces.
 */
export function useViewerParam() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const { state } = useLocation();
  const opened = (state as { viewer?: boolean } | null)?.viewer === true;
  return {
    open: Number(params.get("foto")) || null,
    show: (id: number) => setParams((p) => withParam(p, "foto", String(id)), { state: { viewer: true } }),
    select: (id: number) => setParams((p) => withParam(p, "foto", String(id)), { replace: true, state }),
    close: () => (opened ? navigate(-1) : setParams((p) => withParam(p, "foto", null), { replace: true })),
  };
}
