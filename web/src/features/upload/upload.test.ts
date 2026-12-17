import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Canceled, Control, PartRefused, fieldsFromKey, folderBody, levelsOf, movePath, retryDelay, sendFile, suggestSub } from "./upload";

const fields = { date: "2026-09-06", unknownDay: false, event: "Serra Catarinense", place: "Rio do Rastro", sub: "auto" as const };

describe("folderBody", () => {
  it("builds the fields the server makes the key from, with the sub folder suggested by type", () => {
    expect(folderBody(fields, "a.ARW")).toEqual({ year: "2026", event: "2026-09_Serra Catarinense", day: "2026-09-06", place: "Rio do Rastro", sub: "1-Originals" });
    expect(folderBody(fields, "a.jpg").sub).toBe("2-Exports");
    expect(folderBody({ ...fields, sub: "01-Originals" }, "a.jpg").sub).toBe("01-Originals");
    expect(folderBody({ ...fields, unknownDay: true }, "a.mp4").day).toBe("2026-09-xx");
    expect(folderBody({ ...fields, place: " " }, "a.mp4")).toMatchObject({ day: "", place: "" });
  });
  it("suggests by type", () => {
    expect(["a.arw", "a.HEIC"].map(suggestSub)).toEqual(["1-Originals", "1-Originals"]);
    expect(["a.JPG", "a.jpeg", "a.png"].map(suggestSub)).toEqual(["2-Exports", "2-Exports", "2-Exports"]);
    expect(["a.MP4", "a.mov"].map(suggestSub)).toEqual(["3-Videos", "3-Videos"]);
  });
});

describe("fieldsFromKey", () => {
  it("reads the form back from a key, for resuming", () => {
    expect(fieldsFromKey("2026/2026-09_Serra-Catarinense/2026-09-06_Rio-do-Rastro/01-Originals/a.ARW")).toEqual({ ...fields, sub: "01-Originals" });
    expect(fieldsFromKey("2026/2026-09_Serra/2026-09-06_Rio/3-Videos/a.mp4")).toMatchObject({ sub: "3-Videos" });
    expect(fieldsFromKey("2026/2026-09_Serra/2026-09-xx_Criciuma/a.mp4")).toMatchObject({ date: "2026-09-01", unknownDay: true, place: "Criciuma", sub: "auto" });
    expect(fieldsFromKey("2026/2026-12_Troca/a.jpg")).toMatchObject({ date: "2026-12-01", event: "Troca", place: "" });
    expect(fieldsFromKey("stray.jpg")).toBeNull();
  });
});

const body = new Uint8Array(25).map((_, i) => i);
const start = { status: "upload", id: 5, part_size: 10, parts: [1, 2, 3].map((n) => ({ n, url: `https://b/${n}` })) };

describe("sendFile", () => {
  const calls: { url: string; body?: unknown }[] = [];
  beforeEach(() => {
    calls.length = 0;
    retryDelay.ms = 0;
  });
  afterEach(() => vi.unstubAllGlobals());
  const stubApi = (first: unknown) =>
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      calls.push({ url, body: init.body && JSON.parse(init.body as string) });
      const out = url.endsWith("/complete") ? { id: 9 } : first;
      return new Response(init.method === "DELETE" ? null : JSON.stringify(out), { status: init.method === "DELETE" ? 204 : 200 });
    }));
  const file = () => new File([body], "a.mp4");
  const hooks = () => ({ state: vi.fn(), progress: vi.fn(), uploadId: vi.fn() });

  it("sends the file in parts, at most 3 at a time, then completes with every ETag", async () => {
    stubApi(start);
    let live = 0;
    let peak = 0;
    const sizes: number[] = [];
    const put = vi.fn(async (url: string, blob: Blob, onBytes: (n: number) => void) => {
      live++;
      peak = Math.max(peak, live);
      sizes.push(blob.size);
      await new Promise((r) => setTimeout(r, 5));
      onBytes(blob.size);
      live--;
      return `"e${url.at(-1)}"`;
    });
    const h = hooks();
    const out = await sendFile(file(), folderBody(fields, "a.mp4"), new Control(), h, put);
    expect(out).toEqual({ kind: "done", id: 9 });
    expect(peak).toBe(3);
    expect(sizes.sort((a, b) => a - b)).toEqual([5, 10, 10]);
    expect(calls[0].body).toMatchObject({ name: "a.mp4", size: 25, sha256: expect.stringMatching(/^[0-9a-f]{64}$/) });
    expect(calls.at(-1)).toEqual({ url: "/api/uploads/5/complete", body: { parts: [{ n: 1, etag: '"e1"' }, { n: 2, etag: '"e2"' }, { n: 3, etag: '"e3"' }] } });
    expect(h.progress).toHaveBeenLastCalledWith(1);
  });

  it("retries a failed part 3 times, then gives up with the open upload left for resuming", async () => {
    stubApi(start);
    let tries = 0;
    const flaky = vi.fn(async (url: string) => { if (url.endsWith("/1") && ++tries < 4) throw new Error("rede"); return '"e"'; });
    await expect(sendFile(file(), folderBody(fields, "a.mp4"), new Control(), hooks(), flaky)).resolves.toMatchObject({ kind: "done" });
    expect(flaky).toHaveBeenCalledTimes(6); // part 1: 3 failures and a success; parts 2 and 3: one each

    calls.length = 0;
    const dead = vi.fn(async () => { throw new Error("rede"); });
    await expect(sendFile(file(), folderBody(fields, "a.mp4"), new Control(), hooks(), dead)).rejects.toThrow("rede");
    expect(dead.mock.calls.length).toBeLessThanOrEqual(3 * 4 * 4); // 3 parts in flight, each tried 4 times, over the first round and 3 renewals
    expect(calls.filter((c) => c.url === "/api/uploads")).toHaveLength(4); // the first ask and 3 renewals, then it gives up
    expect(calls.some((c) => c.url.endsWith("/complete") || c.url === "/api/uploads/5")).toBe(false);
  });

  it("sends only the missing parts of a resumed upload and completes with the old ETags too", async () => {
    stubApi({ ...start, parts: [start.parts[2]], done: [{ n: 1, etag: '"old1"' }, { n: 2, etag: '"old2"' }] });
    const put = vi.fn(async () => '"new3"');
    const h = hooks();
    await sendFile(file(), folderBody(fields, "a.mp4"), new Control(), h, put);
    expect(put).toHaveBeenCalledTimes(1);
    expect(calls.at(-1)?.body).toEqual({ parts: [{ n: 1, etag: '"old1"' }, { n: 2, etag: '"old2"' }, { n: 3, etag: '"new3"' }] });
    const sending = h.progress.mock.calls.slice(h.progress.mock.calls.findIndex(([p]) => p === 0) + 1);
    expect(sending[0][0]).toBeCloseTo(0.8); // 20 of 25 bytes were already there
  });

  it("asks again with the hash it has when an URL expired, and goes on with the fresh URLs without hashing again", async () => {
    let asked = 0;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      calls.push({ url, body: init.body && JSON.parse(init.body as string) });
      if (url.endsWith("/complete")) return new Response(JSON.stringify({ id: 9 }));
      asked++;
      // the second answer: part 1 is in the bucket, parts 2 and 3 have new URLs
      return new Response(JSON.stringify(asked === 1 ? start : { ...start, parts: [2, 3].map((n) => ({ n, url: `https://new/${n}` })), done: [{ n: 1, etag: '"e1"' }] }));
    }));
    const put = vi.fn(async (url: string) => {
      if (url.startsWith("https://b/") && !url.endsWith("/1")) throw new PartRefused(403); // expired after a long pause
      return `"e${url.at(-1)}"`;
    });
    const out = await sendFile(file(), folderBody(fields, "a.mp4"), new Control(), hooks(), put);
    expect(out).toEqual({ kind: "done", id: 9 });
    expect(asked).toBe(2);
    expect(calls.filter((c) => c.url === "/api/uploads")[1].body).toEqual(calls[0].body); // the same sha256, no second hashing
    expect(put.mock.calls.filter(([u]) => u === "https://b/2")).toHaveLength(1); // a 403 is not retried
    expect(calls.at(-1)?.body).toEqual({ parts: [{ n: 1, etag: '"e1"' }, { n: 2, etag: '"e2"' }, { n: 3, etag: '"e3"' }] });
  });

  it("does not send what the server already has", async () => {
    stubApi({ status: "exists", id: 3 });
    const put = vi.fn();
    expect(await sendFile(file(), folderBody(fields, "a.mp4"), new Control(), hooks(), put)).toEqual({ kind: "exists", id: 3 });
    expect(put).not.toHaveBeenCalled();
  });

  it("waits while paused and goes on when resumed", async () => {
    stubApi(start);
    const ctl = new Control();
    ctl.pause();
    const put = vi.fn(async () => '"e"');
    const done = sendFile(file(), folderBody(fields, "a.mp4"), ctl, hooks(), put);
    await new Promise((r) => setTimeout(r, 30));
    expect(put).not.toHaveBeenCalled();
    ctl.resume();
    await done;
    expect(put).toHaveBeenCalledTimes(3);
  });

  it("cancel stops the parts and discards the upload on the server", async () => {
    stubApi(start);
    const ctl = new Control();
    const put = vi.fn(async () => { ctl.cancel(); throw new Canceled(); });
    await expect(sendFile(file(), folderBody(fields, "a.mp4"), ctl, hooks(), put)).rejects.toBeInstanceOf(Canceled);
    expect(calls.at(-1)).toMatchObject({ url: "/api/uploads/5" });
  });
});

describe("movePath", () => {
  const f = { date: "2026-10-03", unknownDay: false, event: " Serra / Azul ", place: "Rio do Rastro", sub: "auto" as const };
  it("builds the prefix by the levels of the folder moved", () => {
    expect(movePath(f, levelsOf("2026/2026-09_Serra"))).toBe("2026/2026-10_Serra - Azul");
    expect(movePath(f, levelsOf("2026/2026-09_Serra/2026-09-06_Rio"))).toBe("2026/2026-10_Serra - Azul/2026-10-03_Rio do Rastro");
    expect(movePath({ ...f, unknownDay: true }, levelsOf("2026/2026-09_Serra/2026-09-xx_Rio/02-Exports"))).toBe("2026/2026-10_Serra - Azul/2026-10-xx_Rio do Rastro/02-Exports");
    expect(movePath(f, levelsOf("2026/2026-09_Serra/01-Originals"))).toBe("2026/2026-10_Serra - Azul/01-Originals");
    expect(movePath(f, levelsOf("2026/2026-09_Serra/3-Videos"))).toBe("2026/2026-10_Serra - Azul/3-Videos");
  });
});
