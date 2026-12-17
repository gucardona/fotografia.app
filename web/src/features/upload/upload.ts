import { ApiError, api } from "../../api/client";
import type { UploadStart } from "../../api/types";
import { sha256Hex } from "../../lib/hash";

export type Sub = "1-Originals" | "2-Exports" | "3-Videos" | "01-Originals" | "02-Exports"; // 01-/02-: the older folders

/** What the sheet's form holds. `date` gives the year, the event's month and (unless `unknownDay`) the day folder. */
export interface Fields {
  date: string; // YYYY-MM-DD
  unknownDay: boolean;
  event: string;
  place: string; // empty: the event has no day folders
  sub: "auto" | Sub;
}

export interface FolderBody {
  year: string;
  event: string;
  day: string;
  place: string;
  sub: string;
}

/** Exported JPEG and PNG go to 2-Exports, videos to 3-Videos, the rest (RAW, HEIC) to 1-Originals. */
export function suggestSub(name: string): Sub {
  if (/\.(jpe?g|png)$/i.test(name)) return "2-Exports";
  return /\.(mp4|mov)$/i.test(name) ? "3-Videos" : "1-Originals";
}

/** The folder fields the server builds the key from (it validates and sanitizes them; the key is never ours). */
export function folderBody(f: Fields, fileName: string): FolderBody {
  const [y, m] = f.date.split("-");
  const place = f.place.trim();
  return {
    year: y,
    event: `${y}-${m}_${f.event.trim()}`,
    day: place ? (f.unknownDay ? `${y}-${m}-xx` : f.date) : "",
    place,
    sub: f.sub === "auto" ? suggestSub(fileName) : f.sub,
  };
}

/** The form values of an open upload's folder, to pre-fill the sheet before the person picks the file again. */
export function fieldsFromKey(key: string): Fields | null {
  const m = /^(\d{4})\/\d{4}-(\d{2})_([^/]+)\/(?:(\d{4}-\d{2}-(\d{2}|xx))_([^/]+)\/)?(1-Originals|2-Exports|3-Videos|01-Originals|02-Exports)?\/?[^/]+$/.exec(key);
  if (!m) return null;
  const unknownDay = m[5] === "xx";
  return {
    date: m[4] && !unknownDay ? m[4] : `${m[1]}-${m[2]}-01`,
    unknownDay,
    event: m[3].replaceAll("-", " "),
    place: (m[6] ?? "").replaceAll("-", " "),
    sub: (m[7] as Sub | undefined) ?? "auto",
  };
}

export class Canceled extends Error {}

/** The bucket answered a part with a refusal; 403 means the presigned URL expired. */
export class PartRefused extends Error {
  constructor(readonly status: number) {
    super(`O armazenamento recusou a parte (${status})`);
  }
}

/** Pause and cancel for one file: workers wait at `gate` while paused; a part already in flight finishes. */
export class Control {
  paused = false;
  canceled = false;
  readonly xhrs = new Set<XMLHttpRequest>();
  private waiters: (() => void)[] = [];
  pause() { this.paused = true; }
  resume() { this.paused = false; this.wake(); }
  cancel() { this.canceled = true; for (const x of this.xhrs) x.abort(); this.wake(); }
  private wake() { for (const w of this.waiters.splice(0)) w(); }
  async gate() {
    while (this.paused && !this.canceled) await new Promise<void>((r) => this.waiters.push(r));
    if (this.canceled) throw new Canceled();
  }
}

/** PUTs one part straight to the bucket and returns its ETag. XHR, because fetch cannot report upload progress. */
export function putPart(url: string, body: Blob, onBytes: (n: number) => void, ctl: Control): Promise<string> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    ctl.xhrs.add(x);
    x.open("PUT", url);
    x.upload.onprogress = (e) => onBytes(e.loaded);
    x.onerror = () => reject(new Error("Sem conexão com o armazenamento"));
    x.onabort = () => reject(new Canceled());
    x.onload = () => {
      if (x.status < 200 || x.status > 299) return reject(new PartRefused(x.status));
      const etag = x.getResponseHeader("ETag"); // null unless the bucket's CORS rule exposes it
      if (etag) resolve(etag);
      else reject(new Error("O armazenamento não devolveu o ETag (CORS do bucket)"));
    };
    x.onloadend = () => ctl.xhrs.delete(x);
    x.send(body);
  });
}

export const retryDelay = { ms: 800 }; // tests set it to 0

/** Runs `fn` again after a failure, up to 3 times with growing waits; a cancel stops it at once. */
async function retrying<T>(fn: () => Promise<T>, ctl: Control): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await fn();
    } catch (e) {
      if (e instanceof Canceled || ctl.canceled || attempt >= 3 || (e instanceof PartRefused && e.status === 403)) throw e; // a 403 is an expired URL: only a new one helps
      await new Promise((r) => setTimeout(r, retryDelay.ms * 2 ** attempt));
    }
  }
}

export type Outcome = { kind: "done" | "exists" | "trashed"; id: number };

export interface Hooks {
  state: (s: "hashing" | "sending") => void;
  progress: (p: number) => void;
  uploadId: (id: number) => void;
}

const PARALLEL = 3;
const RENEWALS = 3; // how many times a file may ask for fresh URLs after a part failed for good

/**
 * Sends one file: hash it, ask the server, PUT the missing parts (3 at a time, each retried 3 times) and complete.
 * When a part fails for good (retries used up, or its URL expired after a long pause) it asks the server again with
 * the hash it already has: the server answers with fresh URLs and the parts the bucket holds, and sending goes on
 * without hashing again, up to 3 times. Cancelling discards the multipart upload on the server. `put` is the part
 * sender, replaceable in tests.
 */
export async function sendFile(file: File, folder: FolderBody, ctl: Control, hooks: Hooks, put = putPart): Promise<Outcome> {
  hooks.state("hashing");
  const sha256 = await sha256Hex(file, (p) => {
    if (ctl.canceled) throw new Canceled();
    hooks.progress(p);
  });
  await ctl.gate();
  hooks.progress(0);
  let uploadId = 0;
  try {
    for (let round = 0; ; round++) {
      const start = await api.post<UploadStart>("/uploads", { name: file.name, size: file.size, sha256, folder });
      if (start.status !== "upload") return { kind: start.status, id: start.id };
      uploadId = start.id;
      hooks.uploadId(start.id);
      hooks.state("sending");
      try {
        return { kind: "done", id: await sendParts(file, start, ctl, hooks, put) };
      } catch (e) {
        if (e instanceof Canceled || e instanceof ApiError || ctl.canceled || round >= RENEWALS) throw e; // a refusal of the server itself is final
      }
    }
  } catch (e) {
    if (uploadId && (e instanceof Canceled || ctl.canceled)) await api.del(`/uploads/${uploadId}`).catch(() => {});
    throw e;
  }
}

/** PUTs the parts `start` lists, 3 at a time, then completes the upload and returns the asset's id. */
async function sendParts(file: File, start: UploadStart, ctl: Control, hooks: Hooks, put: typeof putPart): Promise<number> {
  const partSize = start.part_size ?? 0;
  const etags = new Map((start.done ?? []).map((p) => [p.n, p.etag]));
  const total = file.size;
  const sent = new Map<number, number>(); // bytes of each part that reached the bucket, or are on their way
  const size = (n: number) => Math.min(n * partSize, total) - (n - 1) * partSize;
  for (const n of etags.keys()) sent.set(n, size(n));
  const report = () => hooks.progress([...sent.values()].reduce((a, b) => a + b, 0) / total);
  report();
  const queue = [...(start.parts ?? [])];
  const worker = async () => {
    try {
      for (let p = queue.shift(); p; p = queue.shift()) {
        await ctl.gate();
        const blob = file.slice((p.n - 1) * partSize, (p.n - 1) * partSize + size(p.n));
        const { n, url } = p;
        const etag = await retrying(() => put(url, blob, (b) => { sent.set(n, b); report(); }, ctl).catch((e) => { sent.set(n, 0); throw e; }), ctl);
        etags.set(n, etag);
        sent.set(n, size(n));
        report();
      }
    } catch (e) {
      queue.length = 0; // the other workers stop at their next part
      throw e;
    }
  };
  const done = await Promise.allSettled(Array.from({ length: PARALLEL }, worker)); // none still running when a round ends
  for (const d of done) if (d.status === "rejected") throw d.reason;
  const parts = [...etags].map(([n, etag]) => ({ n, etag }));
  return (await api.post<{ id: number }>(`/uploads/${start.id}/complete`, { parts })).id;
}

/** The folder levels of a path: a day folder (`YYYY-MM-DD_Place`) and a sub folder (`1-Originals`) are optional. */
export function levelsOf(path: string): { day: boolean; sub: Sub | "" } {
  const parts = path.split("/");
  return { day: /^\d{4}-\d{2}-(\d{2}|xx)_/.test(parts[2] ?? ""), sub: /^(1-Originals|2-Exports|3-Videos|01-Originals|02-Exports)$/.test(parts[parts.length - 1]) ? (parts[parts.length - 1] as Sub) : "" };
}

/** The prefix a folder move sends, from the sheet's fields and the folder's levels; the server sanitizes the names. */
export function movePath(f: Fields, levels: { day: boolean; sub: Sub | "" }): string {
  const [y, m] = f.date.split("-");
  const clean = (s: string) => s.trim().replaceAll("/", "-");
  const parts = [y, `${y}-${m}_${clean(f.event)}`];
  if (levels.day) parts.push(`${f.unknownDay ? `${y}-${m}-xx` : f.date}_${clean(f.place)}`);
  if (levels.sub) parts.push(levels.sub);
  return parts.join("/");
}
