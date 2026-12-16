# Acceptance checklist

Gustavo walks through this once on the real system (real bucket, real VPS), after the first deploy and the first sync. "CI" names the test that already proves the logic against a fake bucket; the real check is still needed where the item says "real". Tests are Go tests in `internal/` unless marked e2e (Playwright, `web/e2e/app.spec.ts`).

## Login

- [ ] A wrong password shows the message and stays on the login. CI: e2e "a wrong password shows the message and stays on the login", `TestLoginWrongPassword`.
- [ ] The right password opens the Galeria; sign out through Ajustes returns to the login. CI: e2e "signs in to the Galeria ...".

## Index

- [ ] Ajustes shows "Armazenamento configurado"; "Indexar agora" reports counts with "0 falhas". Real. CI: e2e "Ajustes shows the bucket status ...".
- [ ] The old bucket photos show in the Galeria after indexing. Real.

## Thumbnails

- [ ] Photos and videos in a folder show thumbnails. Real (ffmpeg and exiftool on the VPS). CI: `TestGetThumbServesAPrivatelyCachedJPEGAndRegeneratesIt`.

## Upload

- [ ] Send 200 photos from the iPhone: none lost, none duplicated (a second pass reports them as already there). Real. CI: `TestUploadAnExistingHashIsNotSentAgain`, e2e "sends two files (one already there), survives a reload ...".
- [ ] No "não devolveu o ETag" on the phone: the bucket CORS rule works. Real ([b2-setup.md](b2-setup.md) sections 3 and 8).

## Gallery and albums

- [ ] Open a folder and a photo, favorite it, put it in a new album. CI: e2e "opens a folder and a photo, favorites it ...".
- [ ] Albums list the photo and the cover. Real glance.

## Trash

- [ ] Delete a photo, see it in the Lixeira, restore it. CI: e2e "deletes a photo, sees it in the Lixeira and restores it".
- [ ] A restored original has the same hash (download it and compare `sha256sum` with the index). Real. CI: `TestDeleteAndRestoreAnAsset`.

## Move

- [ ] Move a folder to a new name: the right keys in B2 and no leftovers (look in the B2 console). Then rename the same folder on the PC before the next sync run, or the sync undoes the move. Real. CI: e2e "moves a folder to a new name ...", `TestMoveFolderCopiesVerifiesUpdatesThenDeletes`.

## Sharing

- [ ] A password link opens on another device; without the password nothing loads, thumbnails included. Real. CI: e2e "shares a folder with a password ...".
- [ ] Revoke it: the link stops working at once. CI: same e2e, `TestUnknownRevokedAndExpiredLinksAnswerTheSameEverywhere`.
- [ ] A link with an end date stops working once it passes. CI: e2e "a link with an end date stops working ...".
- [ ] A whole folder downloads as ZIP and opens. Real. CI: `TestTheZipStreamsEveryLiveAssetInStoreModeWithUniqueNames`.
- [ ] GPS strip: download an original from a share with `strip_gps` on, then `exiftool -a -G1 -gps:all -xmp:geotag <file>` prints nothing. Real (use a photo that had a position). CI: `TestStripGPSRemovesExifAndXMPPositionAndKeepsThePicture`.
- [ ] An original download follows the redirect to the bucket. Real. CI: e2e "an original download follows the redirect ...".

## CORS

- [ ] The preflight from `https://fotografia.<domain>` answers and one from `https://example.com` does not ([b2-setup.md](b2-setup.md) section 7). Real only: CI's fake bucket answers every origin.

## Purge

- [ ] An item trashed for more than 30 days is purged by the daily job and its object leaves the bucket (older versions stay). Real, or check the logic with CI: `TestPurgeRemovesOnlyWhatHasBeenTrashedFor30Days`.
- [ ] Delete order: delete a test photo in the app, "Excluir agora" BEFORE the next run, delete it on the PC too, run the sync: it does not come back. (If left on the PC, it returns to the Lixeira and loops every 30 days: [sync.md](sync.md) section 7.)
- [ ] A purged photo still on the PC comes back with the sync and lands in the Lixeira. CI: `TestIndexSendsAPurgedHashStraightToTheTrash`; the PC side is real.

## Sync

- [ ] `sync.ps1 -DryRun` lists plausible files and the first real run finishes ([sync.md](sync.md) section 4). Real.
- [ ] A photo sent from the phone appears in `01-Originals` on `D:\Fotos` after the next run, and "Sincronizar pasta" shows it in Lightroom. Real.
- [ ] A file deleted on the PC is still in the bucket after a run (the sync never deletes). Real.

## Deploy and rollback

- [ ] A merge to master deploys and the smoke test of the public URL passes. Real (the `deploy` job).
- [ ] Rollback: `scripts/remote-deploy.sh` goes back to the previous release by itself if `/healthz` does not answer within 10 seconds ([vps-setup.md](vps-setup.md)). Real: deploy once with a deliberately broken release on a spare environment, or at least confirm the `previous` release directory exists under `/opt/fotografia/production/releases`.
