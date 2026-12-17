# PC sync

The bucket is the hub. A scheduled task on the PC keeps `D:\Fotos` and the bucket equal with two additive copies ([scripts/sync.ps1](../../scripts/sync.ps1)): PC to bucket, then bucket to PC. A photo sent from the phone reaches `1-Originals` on the SSD at the next run. It only runs while the PC is on and Gustavo is logged in.

SSD layout: `D:\Fotos\<year>\<YYYY-MM>_<Event>\<YYYY-MM-DD>_<Place>\{1-Originals,2-Exports,3-Videos}` (older folders: `01-Originals`, `02-Exports`), plus `_presets`. Bucket: `gustavo-fotos`, endpoint `s3.us-east-005.backblazeb2.com`.

## 1. Install rclone

`winget install Rclone.Rclone`, or unzip the Windows build from rclone.org and put `rclone.exe` in a folder on `PATH`. Check with `rclone version` in a new PowerShell.

## 2. The PC key

Create `fotografia-pc-sync` as described in [b2-setup.md](b2-setup.md) section 6: that bucket only, `listFiles`, `readFiles`, `writeFiles`, and no `deleteFiles`. B2 shows the value once; paste it only into `rclone config` below, never into a file in the repository. This key never goes on the VPS.

## 3. `rclone config`

Run `rclone config`, then:

1. `n` (new remote), name `b2` (the script's default is `b2:gustavo-fotos`).
2. Storage type: `s3`. Provider: `Other`.
3. Credentials: choose "enter in the next step"; paste the key id as the access key id and the key as the secret.
4. Region: leave empty. Endpoint: `s3.us-east-005.backblazeb2.com`. Leave the rest at the defaults, except: in the advanced options set `no_check_bucket = true` (precaution: a key limited to one bucket may get a 403 on rclone's create-bucket check). Confirm.
5. Check: `rclone lsd b2:` lists the bucket (or `rclone ls b2:gustavo-fotos --max-depth 1`). An access error here means a missing capability (see Troubleshooting).

The config lives in `%APPDATA%\rclone\rclone.conf`. It holds the key: do not copy it anywhere shared.

## 4. First dry run

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\path\to\sync.ps1 -DryRun
```

It runs `rclone copy --dry-run` both ways and changes nothing. Read the log (section 8): each `NOTICE: <file>: Skipped copy as --dry-run is set` line is a file a real run would copy. Expect, on the first run, every file of the old bucket to come down to the SSD and every local file missing from the bucket to go up. Check that the counts are plausible and that no junk (`Thumbs.db`, catalogs) shows up. When it looks right, run it again without `-DryRun`. The first real run can take hours; it resumes where it stopped if interrupted.

Parameters: `-Local` (default `D:\Fotos`), `-Remote` (default `b2:gustavo-fotos`), `-LogDir` (default `%LOCALAPPDATA%\fotografia-sync\logs`), `-BackupDir` (default `D:\Fotos-sync-backup\<date>`, always outside `-Local`; where the download moves a PC file aside when a newer bucket copy replaces it), `-DryRun`.

## 5. Task Scheduler ("Agendador de Tarefas")

Create a task (not "basic"):

- General: name `fotografia-sync`. Leave "Executar somente quando o usuário estiver conectado" selected: no password is stored.
- Triggers: "Ao fazer logon", and a second one, "Diariamente", repeat every 1 hour for 1 day (indefinitely is not needed: the logon trigger restarts it).
- Actions: program `powershell.exe`, arguments `-NoProfile -ExecutionPolicy Bypass -File "C:\path\to\sync.ps1"`.
- Conditions: tick "Iniciar somente se estiver na energia CA" if the PC is a laptop (it is fine to leave it off on a desktop).
- Settings: tick "Executar a tarefa assim que possível após uma inicialização agendada ser perdida" (a PC that was off at the hour). "Não iniciar uma nova instância" stays on; the script also has its own lock, so two runs never overlap.

`-ExecutionPolicy Bypass` applies to this one process only, because the script is unsigned. Keep `sync.ps1` in a folder only Gustavo can write to, since anything that can edit it runs as him.

Right click the task, "Executar", to test it.

## 6. Lightroom Classic

Files pulled into `D:\Fotos` do not appear in Lightroom by themselves. In the Biblioteca module, right click the folder, "Sincronizar pasta...", then "Sincronizar". Do it after a sync that brought files down.

Keep the Lightroom catalog (`.lrcat`) and its previews outside `D:\Fotos` (for example `C:\Users\<you>\Pictures\Lightroom`). The script skips `*.lrcat` (and its `-wal`, `-shm`, `.lock`), `*.lrdata`, `*.lrcat-journal`, and files changed in the last 2 minutes, because a catalog uploaded while Lightroom has it open is corrupt.

The bucket may also hold `Lightroom/` (catalog backups and presets) and `Scripts/` at its root, put there by a separate backup script such as `backup-b2.bat`. The sync ignores both prefixes in both directions, so they never come down into `D:\Fotos`. The same goes for `fotografia.app/`, the app's own area (the daily database backups, see [vps-setup.md](vps-setup.md)): `.db` files never come down into `D:\Fotos`. The app's index skips these prefixes too, so they never show in the Galeria and are never downloaded by the VPS. Keep running that script for them.

## 7. What the sync does not do

- No deletes, renames or moves are carried across. A rename or move on the PC creates a new key in the bucket (the app's index sees the same content at a new key and calls it a move); the old key stays until Gustavo deletes it in the app.
- Deleting needs both sides, in this order: delete in the app and use "Excluir agora" (purge now) BEFORE the next run, then delete on the PC too (pause the scheduled task meanwhile if needed). A file deleted or renamed in Explorer or Lightroom comes back on the next download, and a rename leaves both names on the PC. A file purged in the app but still on the PC is uploaded again, the index puts it straight into the Lixeira, and after 30 days it is purged again: an endless loop that adds a bucket version each time. Delete it on the PC to break it.
- A folder move or rename in the app is undone by the next sync (the PC still has the old folder and uploads it back, and the new one is downloaded) unless the same folder is renamed on the PC before the next run.
- The same file edited on both sides (a re-exported JPEG): the newer one wins. If the bucket copy is newer, the download moves the PC file into `-BackupDir` (`D:\Fotos-sync-backup\<date>`) before replacing it. If the PC copy is newer, the upload overwrites the key and B2 keeps the old one as a version. Lightroom must not have the file open at that moment. After the first real run, look in the backup folder and empty it by hand when you are sure; the sync never does.
- Case: Windows treats `Foo` and `foo` as the same name, the bucket does not, and the app refuses upload keys that differ only in case. The script has no case option, so do not create names on the PC that differ only in case. Known gap.

## 8. Logs

`%LOCALAPPDATA%\fotografia-sync\logs\sync-YYYY-MM-DD.log`, one file a day with both directions. Look for `ERROR` lines and the closing `Transferred:` summary. The script's own lines (errors, "is empty", "Another sync is running", `done:`) are appended to the same file, so they are there even when the task runs unattended. They say `done: upload=0 download=0`; non-zero is the rclone exit code, and the task's "Last Run Result" shows the worst one.

## 9. Check that it works

- [ ] Send a photo from the phone through the app, wait for the next run (or run the task), and find it in `1-Originals` of its folder on `D:\Fotos`.
- [ ] Put a test file in a new folder under `D:\Fotos`, run the task, and see it in the app after the next automatic index (or "Indexar agora" in Ajustes).
- [ ] Two clicks on "Executar" in a row: the second logs "Another sync is running".

## 9b. Stars and colors

The `.xmp` sidecars that Lightroom Classic writes next to each raw (`DSC00815.xmp`) are synced like any other file, and the app reads `xmp:Rating` (stars) and `xmp:Label` (color) from them and shows both on the photo with the same name (`DSC00815.ARW`). For JPEG, DNG and HEIC the app reads the XMP inside the file. For this to work, Lightroom Classic needs "Gravar alterações automaticamente em XMP" on (Catálogo > Configurações do catálogo > Metadados). Flags (pick/reject) stay in the catalog and do not arrive. Lightroom mobile ratings do not arrive either unless the mobile library is synced to Classic.

## 10. Troubleshooting

- Access denied / 403 in the log: the key lacks a capability. Check the three in [b2-setup.md](b2-setup.md) section 6; rclone may also need `listAllBucketNames`. Never add `deleteFiles`.
- `RequestTimeTooSkewed` or signature errors: the PC clock is off. Sync it in Windows (Data e hora, "Sincronizar agora").
- "is empty" or "does not exist": the SSD is not mounted or the drive letter changed. Fix the letter or pass `-Local`.
- Locked or in-use files: they are skipped (`--min-age 2m` covers most) and picked up on the next run. Close Lightroom's export if it persists.
- "Another sync is running": a previous run is still going; large first runs can take a while.
