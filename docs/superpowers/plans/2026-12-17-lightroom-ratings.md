# Lightroom stars and color labels from XMP

Decided with Gustavo on 2026-12-17. Lightroom Classic on the PC writes XMP automatically: `DSC00815.xmp` next to each ARW (stars `xmp:Rating`, color `xmp:Label`), and inside JPEG/DNG files. The PC sync uploads the sidecars. Lightroom mobile is not synced with Classic, so its ratings never reach the bucket (out of reach, documented). Flags (pick/reject) stay in the catalog and are out of scope.

Today the index files every `.xmp` as kind `preset` (`internal/library/index.go`, `kindOf`), so the ~837 sidecars of the first index show up as presets.

## Design

1. **Sidecars are not presets.** `kindOf`: `.xmp` is `preset` only under `_presets/`; elsewhere it is `other`. Migration `0009_ratings.sql` (additive): `UPDATE assets SET kind = 'other' WHERE kind = 'preset' AND key NOT LIKE '\_presets/%' ESCAPE '\'`, and new columns `assets.rating INTEGER` (0..5, NULL unknown) and `assets.label TEXT` (Lightroom's label text as written, e.g. `Vermelho` or `Red`; NULL none).
2. **Reading a sidecar.** The index already streams every new or changed object to hash it. For a non-preset `.xmp` it also parses the bytes (a tee into a small parser, capped at 1 MiB; bigger sidecars are not parsed) for `xmp:Rating` and `xmp:Label`, both as attributes (`xmp:Rating="3"`) and as elements (`<xmp:Rating>3</xmp:Rating>`), with `encoding/xml` (no new dependency). Rating outside 0..5 (Lightroom writes -1 for rejected in some versions) → NULL. The sidecar's own row stores the parsed `rating`/`label`.
3. **Linking to the photo.** At the end of each index run (and right after the migration via the existing start-up backfill hook, idempotent), one SQL statement copies each live sidecar's `rating`/`label` to the live photo/video in the same folder with the same base name, case-insensitive, any extension (`DSC00815.xmp` → `DSC00815.ARW`). Lightroom names sidecars by replacing the extension; that is the only rule. A photo whose sidecar disappears keeps its last values (the index never erases user-visible data on a missing file).
4. **Embedded XMP (JPEG, DNG, HEIC).** When the thumbnails read the EXIF (`readMeta`), also read `-XMP-xmp:Rating` and `-XMP-xmp:Label`; set them on the asset only when no sidecar value exists for it (a sidecar wins for raws).
5. **UI.**
   - Viewer panel: a line `Avaliação` with `★★★☆☆` (aria-label `3 de 5 estrelas`) when rating > 0, and `Cor` with a small colored dot plus the label text when a label exists (map the usual names in pt-BR and English — Vermelho/Red, Amarelo/Yellow, Verde/Green, Azul/Blue, Roxo/Purple — to dot colors; unknown names show the text only).
   - Grid: a small badge with the stars count (e.g. `★3`) on the tile when rating > 0. Nothing when 0/NULL.
   - Fotos filters: `Estrelas` select (`Todas`, `1 ou mais`, … `5`) → `rating_min`; `Cor` select from facets (`labels` added to `/api/assets/facets`) → `label`. Both in the URL like the others.
   - API items gain `rating` and `label`.
6. **Docs:** `docs/ops/sync.md`: the sidecars are synced and the app reads stars and colors from them; Lightroom Classic's "Gravar alterações automaticamente em XMP" must be on; Lightroom mobile ratings do not arrive unless synced to Classic.
7. **Out of scope:** writing ratings back, flags, keywords, Lightroom mobile.

## Tests

- Go: migration re-kinds sidecars and leaves `_presets/` ones; parser table (attribute, element, missing, -1, garbage, over 1 MiB); index links a sidecar to `DSC00815.ARW` and `dsc00815.arw`, both orders (sidecar indexed before or after the photo), updates when the sidecar's ETag changes, keeps values when the sidecar is gone; embedded rating from a JPEG fixture (write one with exiftool into a copy of `photo.jpg`, record how in testdata README) and sidecar precedence; `/api/assets?rating_min=3&label=…`, facets `labels`; uploads of a non-preset `.xmp` are unchanged (the upload sheet still sends `.xmp` to `_presets/`).
- Web (vitest): stars and color in the viewer (with aria-label), tile badge, the two filters and their URL params.
- e2e: a seeded photo with a rating shows the badge and filters by `Estrelas`.

## Done when

gofmt, vet, `go test -race ./...`, web lint/typecheck/vitest/build, e2e pass; golangci-lint in CI.
