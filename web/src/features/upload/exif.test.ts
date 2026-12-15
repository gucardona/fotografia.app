import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { shotDate } from "./exif";

const sample = (name: string) => new Blob([readFileSync(`../internal/thumbs/testdata/${name}`)]);

describe("shotDate", () => {
  it("reads DateTimeOriginal from a JPEG and from an ARW", async () => {
    expect(await shotDate(sample("photo.jpg"))).toBe("2024-05-17");
    expect(await shotDate(sample("sample.arw"))).toBe("2023-01-02");
  });

  it("is null for a JPEG without it, a video and garbage", async () => {
    expect(await shotDate(sample("portrait.jpg"))).toBeNull();
    expect(await shotDate(sample("clip.mp4"))).toBeNull();
    expect(await shotDate(new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff])]))).toBeNull();
    expect(await shotDate(new Blob([]))).toBeNull();
  });
});
