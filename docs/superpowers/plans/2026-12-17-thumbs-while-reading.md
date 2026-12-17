# Thumbnails while the index reads, and the percentage by bytes

Decided with Gustavo on 2026-12-17. In the first real index (1,923 objects, 38 GB to read) the thumbnails, and with them the dates, only start once every object has been read, so the Galeria shows broken images and "Sem data" for half an hour or more. And the reading line said "4 de 1.923 (0%)" while 0.7 GB of 38.3 GB (2%) were read, because the percentage counts objects and the estimate counts bytes.

## Design

1. **Thumbnails start during the reading phase.** While `library.Index` runs, the run in `internal/api/index.go` also runs `thumbs.Run` in a loop on the server's context: run it, and when it handled nothing, wait 15 s and run it again, until the reading is over; then one last `thumbs.Run` (the existing thumbnails phase) picks up what is left. `thumbs.Run` already serialises itself and only takes assets with `width IS NULL`, so the loop never makes the same thumbnail twice at once and assets inserted after a run's listing are picked up by the next one. No change to `library.Index` beyond what it has.
2. **Progress:** during the reading phase the progress also carries the thumbnails done so far (`thumbs_done` accumulates across the loop's runs; `thumbs_total` is done plus what the latest run listed). Ajustes shows two lines while reading: `Lendo arquivos: …` and, once any thumbnail is done, `Miniaturas: 120 prontas` (no total or estimate while the reading still adds assets). The thumbnails phase keeps its line with total and estimate.
3. **The reading percentage follows the bytes**, like the estimate: `Lendo arquivos: 4 de 1.923 · 0,7 de 38,3 GB (2%) · faltam cerca de 31 min`. When `bytes_total` is 0 (only zero-byte objects), fall back to the object count.
4. **CPU:** the loop uses the same two workers (`_workers`), so at most two exiftool/ffmpeg at once, as today.
5. **Out of scope:** a queue fed by the index, priorities, thumbnails for the folder the user is looking at first.

## Tests

- Go: with a fake bucket and a slow read (a Store wrapper that delays Get for the object reads, or the existing hold helpers), thumbnails of assets read early exist before the reading ends; the run still ends with every thumbnail made once (no double generation: count calls of the generator or check `thumb_failed`/width set exactly once); progress during reading reports `thumbs_done > 0` at some point; cancellation via the server's context stops both.
- Web (vitest): reading line with the bytes percentage and the fallback; the second "Miniaturas: N prontas" line during reading; the thumbnails-phase line unchanged.

## Done when

gofmt, vet, `go test -race ./...`, web lint/typecheck/vitest/build, e2e pass; golangci-lint in CI. `docs/ops/vps-setup.md` says thumbnails start while the index reads.
