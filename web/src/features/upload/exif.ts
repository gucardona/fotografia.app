/**
 * The day a photo was taken (YYYY-MM-DD), from its EXIF DateTimeOriginal, or null when it has none. Reads the
 * start of JPEG and TIFF-based RAW (ARW) files only. shortcut: HEIC and video are not read (their date sits in
 * boxes far into the file); the caller falls back to the file's lastModified.
 */
export async function shotDate(file: Blob): Promise<string | null> {
  try {
    const v = new DataView(await file.slice(0, 1 << 20).arrayBuffer());
    return dateIn(v);
  } catch {
    return null; // a read past the end of a damaged file
  }
}

function dateIn(v: DataView): string | null {
  let tiff = 0;
  if (v.byteLength > 4 && v.getUint16(0) === 0xffd8) {
    let p = 2;
    for (;;) {
      if (p + 4 > v.byteLength || v.getUint8(p) !== 0xff) return null;
      const marker = v.getUint8(p + 1);
      const len = v.getUint16(p + 2);
      if (marker === 0xda) return null; // the image data starts: no EXIF before it
      if (marker === 0xe1 && v.getUint32(p + 4) === 0x45786966 && v.getUint16(p + 8) === 0) {
        tiff = p + 10;
        break;
      }
      p += 2 + len;
    }
  }
  const order = v.getUint16(tiff);
  if (order !== 0x4949 && order !== 0x4d4d) return null;
  const le = order === 0x4949;
  if (v.getUint16(tiff + 2, le) !== 42) return null;

  /** The value or offset field of tag `tag` in the IFD at `ifd` (relative to the TIFF header). */
  const find = (ifd: number, tag: number): number | null => {
    const n = v.getUint16(tiff + ifd, le);
    for (let i = 0; i < n; i++) {
      const e = tiff + ifd + 2 + 12 * i;
      if (v.getUint16(e, le) === tag) return v.getUint32(e + 8, le);
    }
    return null;
  };
  const exif = find(v.getUint32(tiff + 4, le), 0x8769);
  const at = exif === null ? null : find(exif, 0x9003);
  if (at === null) return null;
  let s = "";
  for (let i = 0; i < 10; i++) s += String.fromCharCode(v.getUint8(tiff + at + i));
  const m = /^(\d{4}):(\d{2}):(\d{2})$/.exec(s);
  return m ? `${m[1]}-${m[2]}-${m[3]}` : null;
}
