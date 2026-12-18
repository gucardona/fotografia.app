import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { ApiError, api } from "./client";
import type { Album, AssetDetail, AssetPage, Facets, FolderNode, Me, OpenUpload, Share, TrashPage } from "./types";

export const useMe = () => useQuery({ queryKey: ["me"], queryFn: () => api.get<Me>("/me"), staleTime: 60_000 });

const anyMoving = (list: FolderNode[] | undefined): boolean => !!list?.some((f) => f.moving || anyMoving(f.children));

/** The folder tree; while a folder is being moved it asks again every 2 s, so "movendo…" ends by itself. */
export const useFolders = () =>
  useQuery({ queryKey: ["folders"], queryFn: () => api.get<FolderNode[]>("/folders"), refetchInterval: (q) => (anyMoving(q.state.data) ? 2000 : false) });

/** Keeps the previous tab's pages on screen while another tab of the same listing loads, so the tabs do not blink. */
const sameListing = <T,>(prev: T | undefined, q: { queryKey: readonly unknown[] } | undefined, key: unknown) =>
  q?.queryKey[1] === key ? prev : undefined;

/** The assets of a folder (and the folders under it), a page at a time; the cursor is the server's. `edited` is the tab ("1", "0" or ""). */
export const useFolderAssets = (id: number, edited = "") =>
  useInfiniteQuery({
    queryKey: ["folder-assets", id, edited],
    initialPageParam: "",
    queryFn: ({ pageParam }) => api.get<AssetPage>(`/folders/${id}/assets?${edited ? `edited=${edited}&` : ""}cursor=${encodeURIComponent(pageParam)}`),
    getNextPageParam: (p) => p.next_cursor ?? undefined,
    placeholderData: (prev, q) => sameListing(prev, q, id),
  });

/** Every photo in one timeline, newest day first, a page at a time; `filters` is the query string of the filters (no cursor), `edited` the tab. */
export const useAllAssets = (filters: string, edited = "") =>
  useInfiniteQuery({
    queryKey: ["all-assets", filters, edited],
    initialPageParam: "",
    queryFn: ({ pageParam }) => api.get<AssetPage>(`/assets?${filters}${filters ? "&" : ""}${edited ? `edited=${edited}&` : ""}cursor=${encodeURIComponent(pageParam)}`),
    getNextPageParam: (p) => p.next_cursor ?? undefined,
    placeholderData: (prev, q) => sameListing(prev, q, filters),
  });

/** The cameras and lenses the filters of Fotos offer. */
export const useFacets = () => useQuery({ queryKey: ["asset-facets"], queryFn: () => api.get<Facets>("/assets/facets") });

/** One asset's detail; a 404 (trashed, gone, not a photo) is final, so it is not retried. */
export const useAsset = (id: number) =>
  useQuery({ queryKey: ["asset", id], queryFn: () => api.get<AssetDetail>(`/assets/${id}`), retry: (n, e) => !(e instanceof ApiError && e.status === 404) && n < 2 });

/** The trash, newest deletion first, a page at a time. */
export const useTrash = () =>
  useInfiniteQuery({
    queryKey: ["trash"],
    initialPageParam: "",
    queryFn: ({ pageParam }) => api.get<TrashPage>(`/trash?cursor=${encodeURIComponent(pageParam)}`),
    getNextPageParam: (p) => p.next_cursor ?? undefined,
  });

export const useShares = () => useQuery({ queryKey: ["shares"], queryFn: () => api.get<Share[]>("/shares") });

export const useAlbums = () => useQuery({ queryKey: ["albums"], queryFn: () => api.get<Album[]>("/albums") });

export const useAlbumAssets = (id: number) => useQuery({ queryKey: ["album-assets", id], queryFn: () => api.get<AssetPage>(`/albums/${id}/assets`) });

/**
 * Keeps every tab in sync: one stream per signed-in user tells it when anything they can see changed
 * (in this tab or another one). Also catches up after a reconnect and when the page
 * comes back after a while hidden. The browser reconnects the SSE by itself.
 */
export function useEvents(enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      clearTimeout(timer); // trailing debounce: a burst of notices becomes one round of refetches
      timer = setTimeout(() => void qc.invalidateQueries(), 150);
    };

    let es: EventSource | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let wait = 5_000;
    const connect = () => {
      clearTimeout(retry);
      const reopening = es !== undefined;
      let opened = false;
      const source = new EventSource("/api/events", { withCredentials: true });
      es = source;
      source.onmessage = refresh;
      source.onopen = () => {
        // a reconnect: whatever changed while disconnected was never announced
        if (opened || reopening) refresh();
        opened = true;
        wait = 5_000;
      };
      source.onerror = () => {
        // the browser retries network drops by itself, but gives up for good when a reconnect gets a non-200
        // (a 502 during a deploy, a 401 once the session is gone); a 401 ends up at the login, which unmounts this
        if (source.readyState !== EventSource.CLOSED) return;
        source.close();
        retry = setTimeout(connect, wait);
        wait = Math.min(wait * 2, 30_000);
      };
    };
    connect();

    let hiddenAt = 0;
    const onVisibility = () => {
      if (document.hidden) {
        hiddenAt = Date.now();
        return;
      }
      if (es?.readyState === EventSource.CLOSED) connect();
      else if (hiddenAt && Date.now() - hiddenAt > 30_000) refresh(); // a sleeping device may have missed notices
    };
    document.addEventListener("visibilitychange", onVisibility);

    return () => {
      es?.close();
      clearTimeout(timer);
      clearTimeout(retry);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [enabled, qc]);
}

/** The uploads that were started and not finished, for resuming after a reload. */
export const useOpenUploads = (enabled: boolean) => useQuery({ queryKey: ["uploads"], queryFn: () => api.get<OpenUpload[]>("/uploads"), enabled });
