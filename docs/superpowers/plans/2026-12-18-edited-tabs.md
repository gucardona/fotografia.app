# Plan: edited tabs (issue #67)

1. API, test first (`gallery_test.go`, `timeline_test.go`): `edited=1|0` on both listings, `counts` on the first page, 400 for a bad value. Add `_unedited` next to `_editLive` in `assets.go`.
2. Web, test first: `useFolderAssets(id, edited)` and `useAllAssets` send `edited`; `AssetPage.counts`. A `useTab` hook reads and writes `?aba=` and falls back to Todas when `counts.edited` is 0. Tabs with `Segmented` on `Folder.tsx` and `Fotos.tsx`.
3. e2e: the seeded event opens on Editadas without the unedited RAW, Não editadas lists it.
4. go test, vitest, tsc, biome, e2e; draft PR; merge; check the deploy.
