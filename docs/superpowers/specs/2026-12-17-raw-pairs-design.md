# Edited/RAW pairs and before/after compare: design

Issue: to be opened with the plan. Date: 2026-12-17.

## Why

Gustavo shoots RAW (Sony ARW) and exports the photos he edits in Lightroom as JPEG with the same file name (`1-Originals/DSC00815.ARW` and `2-Exports/DSC00815.jpg`). Today the gallery shows both, so every edited photo appears twice. He wants the grid to show the edited version only, and the viewer to show the RAW behind it, including a before/after slider. Production data: 303 exported JPEG/PNG, 284 of them with an ARW of the same name in the same event.

## Goals

- Grids show one tile per pair: the edited file. A RAW without an export still shows on its own.
- Inside the originals sub folder itself (`1-Originals`, `01-Originals`, `1. ALL RAW`…), every RAW shows, and a RAW that has an edit carries a mark "Editada", so Gustavo sees at a glance what he already edited (decided by Gustavo; the stars he sets in Lightroom are not reliable enough for this).
- The viewer of a paired photo offers **Editada | RAW | Comparar**.
- **Comparar** shows the RAW and the edit stacked, with a vertical line the person drags: on one side of the line the RAW, on the other the edit.
- Favorite, stars and color count for the pair.

## Non-goals

- Pairing HEIC, videos or anything but ARW with JPEG/PNG.
- Pairing or unpairing by hand. Different names are not paired.
- Changes to albums (they keep exactly what was added), the trash, or uploads.

## Anti-goals

- A photo disappearing from every grid. A RAW is hidden only while its edit is live and visible.
- Pairing two unrelated photos that share a camera counter (DSC00815 in two trips).

## Approaches

- **A. Link the pair at index time (chosen by Gustavo).** A column on the RAW names its edit; a pass after each index run (and at startup) recomputes it, like `LinkSidecars`. Grid queries skip RAWs that have an edit. Cheap queries, one rule.
- B. Compute pairs at query time: every grid query, count and cover repeats the name match. Heavier and duplicated. Rejected.
- C. Group in the browser: breaks paging ("Carregar mais") and the folder counts. Rejected.

## Design

### Data

Migration `0010_pairs.sql`: `ALTER TABLE assets ADD COLUMN edit_id INTEGER REFERENCES assets(id) ON DELETE SET NULL;` and an index on `edit_id`. Additive; rollback note in the file as in 0009.

### Pairing rule (`library.LinkPairs`)

- RAW: key ends in `.arw` (any case), kind photo, live (`deleted_at IS NULL`), `hidden = 0`.
- Edit: key ends in `.jpg`, `.jpeg` or `.png`, kind photo, live, not hidden.
- Same event: the first two key segments are equal (`2026/2026-09_Serra-Catarinense`), whatever the day or sub folders below.
- Same stem: the file name without its extension, case-insensitive.
- A stem with more than one RAW in the event is ambiguous: no pair. With more than one edit, the RAW pairs with the edit of the lowest id (the others show on their own). *Builder's call is fine if a cleaner tie-break shows up.*
- The pass recomputes every link: sets `edit_id` where the rule holds and clears it where it no longer does (edit deleted, hidden, moved to another event). Idempotent.
- Runs at the end of each index run (after `LinkSidecars`) and at startup (after `LinkSidecars`), and after a delete, restore or folder move, so a deleted edit brings its RAW back at once. *Builder may run it in fewer places if each of those paths already ends in an index-like step.*

### Server

- `_visible` stays as is. A paired RAW is hidden only from a listing that also holds its edit:
  - Timeline and its facets (`timeline.go`): the edit is always there, so `AND a.edit_id IS NULL`.
  - A folder's listing (`assets.go`) and the visitor's folder listing (`visitor.go`, which also feeds the visitor ZIP): `AND (a.edit_id IS NULL OR a.edit_id NOT IN (SELECT id FROM assets WHERE folder_id IN sub))`, `sub` being the folder's subtree as today. So the event and day folders show one tile per pair, and `1-Originals` (where the edit is not) shows every RAW.
  - Folder tree counts and covers (`folders.go`): a folder's count equals the number of tiles its page shows, by the same rule. No folder drops out of the tree because its RAWs are paired. *How to compute it per subtree is the builder's call; the library is a few thousand assets.*
  - Albums, single-asset reads, downloads and shares by asset keep `_visible`, so a RAW can still be opened by id. A folder's chosen cover stays valid even if it is a paired RAW.
- Grid items of an edit carry the pair's marks: `favorite` is the edit's OR the RAW's, `rating` and `label` are the edit's, else the RAW's (the stars come from the XMP next to the RAW). Same expression for the Fotos filters `favorite`, `rating_min` and `label`. Items also get `raw_id` (null when unpaired) and `edited` (true for a RAW that has an edit). The tile of a pair shows a small `RAW` badge; the tile of an edited RAW (seen in the originals folder) shows `Editada`, and its aria-label says ", editada".
- The detail (`GET /api/assets/{id}`) gets `raw_id` (the RAW whose `edit_id` is this asset, or null). The viewer reads the RAW's own detail with the same endpoint.
- Setting favorite on either member sets both (`WHERE id = ? OR edit_id = ? OR id = (SELECT edit_id FROM assets WHERE id = ?)`).

### Viewer (admin)

- Shown only when the detail has `raw_id`: a segmented control **Editada | RAW | Comparar** over the photo. Default Editada. Moving to the next or previous photo keeps the chosen mode when that photo has a pair, else falls back to Editada.
- **Editada / RAW:** swap the photo (`thumb/large` of the chosen asset) and the info panel (camera, lens, size, date and folder of the chosen asset). "Baixar original" and "Excluir foto" act on the asset on screen.
- **Comparar:** the RAW and the edit in the same box, each `object-fit: contain`; the edit on top, clipped with `clip-path: inset(0 0 0 X%)`; a vertical line with a round handle at X. Drag with a pointer (mouse or touch, `touch-action: none` on the stage while comparing). Starts at 50%. Keyboard and screen reader: a visually hidden `<input type="range">` labelled "Posição da comparação" drives X. Labels "RAW" and "Editada" in the top corners of each side. While comparing, a click on the photo does not toggle full screen (the drag would fight it); the button and `f` still do.
- If the export was cropped, the two images will not line up exactly. Accepted: no alignment logic.

### Visitor

No pair UI. Paired RAWs are not listed (see `_inGrid`), so a shared folder shows the edits.

## Constraints

- Production data is never reset; the migration is additive.
- Go `net/http` + SQLite, React 19 + TanStack Query, the project's own components (`Segmented`), test first, e2e on desktop and phone.

## Left to the builder

- Exact SQL of `LinkPairs` (a temp table or a CTE), and how the grid query joins the RAW for the marks.
- The handle's look, within the viewer's current dark stage style.
- Test fixtures: a tiny ARW already exists (`internal/thumbs/testdata/sample.arw`); e2e seeds can use a JPEG renamed with the same stem.
