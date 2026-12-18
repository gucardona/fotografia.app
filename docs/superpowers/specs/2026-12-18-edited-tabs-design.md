# Editadas / Não editadas / Todas (issue #67)

Approved by Gustavo on 2026-12-18.

## Problem

Selected and edited photos sit mixed with RAWs that were never edited.

## Design

- Tabs at the top of a folder page (event, day, any sub folder) and of Fotos: **Editadas**, **Não editadas**, **Todas**, each with its count.
- **Não editadas**: a listed ARW without a live edit (`lower(key) LIKE '%.arw' AND NOT _editLive`).
- **Editadas**: every other listed item: exports, phone photos, videos, and a RAW whose edit lives outside the folder (inside `1-Originals` the edited RAWs land here).
- **Todas**: the listing as it is today.
- The page opens on Editadas; when the first page says there are no edited items, it shows Todas. The tab lives in the URL as `?aba=nao-editadas|todas` (Editadas is the absence).
- Server: `GET /api/folders/{id}/assets` and `GET /api/assets` take `edited=1|0` (anything else is 400). The first page (no cursor) carries `counts: {edited, unedited}` for the listing without the tab filter, with the other filters applied.
- Visitor links do not change. No migration.

## Not doing

Other RAW extensions (pairs only know ARW), tabs on albums and on the visitor page.
