import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import { Sha256, sha256Hex } from "./hash";

const text = (s: string) => new TextEncoder().encode(s);
const hexOf = (b: Uint8Array) => new Sha256().update(b).hex();

describe("sha256", () => {
  it("matches the NIST vectors", () => {
    expect(hexOf(text(""))).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    expect(hexOf(text("abc"))).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    expect(hexOf(text("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"))).toBe("248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1");
  });

  it("gives the same digest however the input is cut into chunks, around the 55, 56, 63, 64 and 65 byte edges", () => {
    for (const n of [55, 56, 63, 64, 65, 119, 120, 1000]) {
      const data = Uint8Array.from({ length: n }, (_, i) => (i * 7 + 3) % 256);
      const want = createHash("sha256").update(data).digest("hex");
      for (const cut of [1, 7, 64, 100]) {
        const h = new Sha256();
        for (let i = 0; i < n; i += cut) h.update(data.subarray(i, i + cut));
        expect(h.hex(), `${n} bytes in pieces of ${cut}`).toBe(want);
      }
    }
  });

  it("hashes a file across several 4 MiB chunks and reports progress", async () => {
    const data = Uint8Array.from({ length: 9 << 20 }, (_, i) => i % 251);
    const seen: number[] = [];
    const got = await sha256Hex(new Blob([data]), (p) => seen.push(p));
    expect(got).toBe(createHash("sha256").update(data).digest("hex"));
    expect(seen.at(-1)).toBe(1);
    expect(seen.length).toBe(3);
  });
});
