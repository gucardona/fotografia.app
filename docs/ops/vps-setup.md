# One-time VPS setup

Do this once, as root, on the VPS. After that, GitHub Actions handles the deploys (`.github/workflows/ci.yml`). Never write the apps' domain in the repository: this page says `<domain>`.

**The deploy runs only on a push to `master`.** Branches and pull requests only run the tests and the build; they never publish.

Layout: binaries in `/opt/fotografia/production/{releases,current}`, data in `/var/lib/fotografia/production`, configuration in `/etc/fotografia/production.env`. The app listens on `127.0.0.1:8003`.

## 0. Confirm the port

```bash
ss -ltnp
```

8003 must be free. If another service holds it, pick the next free port and change it here, in `ci.yml` (`PORT`) and in `FOTOGRAFIA_ADDR` below.

## 1. Users and directories

The `deploy` user and its SSH key already exist (they are shared by the apps); the app gets its own system user.

```bash
useradd --system --home /var/lib/fotografia --shell /usr/sbin/nologin fotografia

install -d -o deploy -g deploy /opt/fotografia/production /opt/fotografia/production/releases # the deploy creates the current link inside production
install -d -o fotografia -g fotografia -m 750 /var/lib/fotografia/production
install -d /etc/fotografia
```

## 2. Configuration

`/etc/fotografia/production.env`:

```
FOTOGRAFIA_ADDR=127.0.0.1:8003
FOTOGRAFIA_DB_PATH=/var/lib/fotografia/production/fotografia.db
FOTOGRAFIA_BACKUP_DIR=/var/lib/fotografia/production/backups
FOTOGRAFIA_B2_ENDPOINT=https://s3.us-east-005.backblazeb2.com
FOTOGRAFIA_B2_BUCKET=<bucket>
FOTOGRAFIA_B2_KEY_ID=<application key id, restricted to this bucket>
FOTOGRAFIA_B2_APP_KEY=<application key>
```

The four `FOTOGRAFIA_B2_*` variables go together (all or none). Without them the app runs but `POST /api/index` answers 503. The app indexes the bucket by itself: by default once a day at 03:00 (`FOTOGRAFIA_TZ`, America/Sao_Paulo unless changed), at the first hourly check of the housekeeping loop at or after that hour, so the precision is one hour. Change it in Ajustes, "Indexação automática": off, every hour, every 6 hours or once a day at a chosen hour; it is saved in the database (`settings` table) and the last automatic start shows below it. "Indexar agora" in Ajustes or `fotografia admin index` (run as the service user with the same variables) index on demand. An automatic run is skipped, and tried again at the next check, while a run or a folder move is going.

**Trash and moves.** Nothing new to enable: there is no extra timer or unit. Once a day (also right after a start) the same loop aborts multipart uploads left open for more than 24 h, in the bucket and in the app's list of open uploads (`stale uploads aborted` in the log; an abort that fails is logged by upload id and tried again the next day). The service purges the trash itself, once a day (its housekeeping loop checks hourly and runs the purge when 24 h have passed, also right after a start): every photo trashed more than 30 days ago has its object deleted from the bucket, its thumbnails removed and its row dropped, and its sha256 goes to `purged` so the same file coming back from the PC lands in the trash again. This needs the B2 application key to allow `deleteFiles` (and `writeFiles` and `listFiles`, which uploads and the index already need); B2 keeps the deleted versions until the bucket's lifecycle rule removes them, which is intended. A purge that fails for one photo is logged (`purge: asset kept for the next run`, with the id) and tried again the next day. Folder moves (a copy of every object under a new prefix, then the old ones deleted) use the same key: `readFiles`, `writeFiles` and `deleteFiles`. One move runs at a time. A restart in the middle marks it failed ("interrompido") and leaves the library as it was; the copies it had made stay in the bucket under the new prefix, and the next try is refused ("Já existe um arquivo no armazenamento…") until Gustavo deletes them there. A move whose last step could not delete an old object logs `move: old object kept, delete it by hand` with the key; the library already points at the new key and the next index run counts the leftover as a duplicate. After restoring an old database backup, the library no longer matches the bucket, and the service purges the trash on its own at start (the new database may list as trashed something the old one had restored). Run `fotografia admin index` with the service stopped, and only then start it; the app has no switch to start without the purge. The index and a folder move refuse to run at the same time (409 in the app, an error in the command). A single file over 5 GB cannot be copied by the bucket in one request, so a folder holding one is refused.

`FOTOGRAFIA_COOKIE_SECURE` stays at the default (`true`), so access must be over HTTPS (step 4). The file holds secrets (the B2 key), so make it readable by root only (systemd reads it as root before starting the app as the `fotografia` user):

```bash
chown root:root /etc/fotografia/production.env
chmod 600 /etc/fotografia/production.env
```

## 3. systemd

From a clone of the repository:

```bash
install -m 644 deploy/fotografia@.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable fotografia@production   # only starts after the first deploy
```

Minimum permission for the deploy user to restart only this service, in `/etc/sudoers.d/fotografia-deploy` (validate with `visudo -c`):

```
deploy ALL=(root) NOPASSWD: /usr/bin/systemctl restart fotografia@production
```

The unit is hardened: the app only writes to `/var/lib/fotografia/production`, has no root capabilities, only opens IPv4/IPv6 and local network sockets, and can only make the common system calls of services. The thumbnails need these tools, which Gustavo installs once: `apt-get install -y libimage-exiftool-perl ffmpeg libheif-examples libheif-plugin-libde265` (`heif-convert` decodes the iPhone's HEIC; without the plugin it fails with "Unsupported codec"). The app runs them without a shell, with a timeout of 2 minutes each, in a private directory under `$TMPDIR` (`/tmp` by default) where it copies one original at a time, so a video needs that much free space; the thumbnails are written to `thumbs/` next to the database, inside the writable directory above. Nothing in the unit needs relaxing. `fotografia admin index` also makes the pending thumbnails and waits for them; `POST /api/index` starts the index in the background and answers at once; the thumbnails start while the index still reads (every 15 s a run makes those of the files already read, with the same two workers), so the gallery fills in during a long first index, and a last run after the reading makes what is left; the run belongs to the server, so closing the tab or locking the phone does not stop it, and Ajustes shows its progress and an estimate (`GET /api/index`, kept in memory). A restart stops the run and forgets its progress: click "Indexar agora" again, it resumes. On shutdown the service waits up to 5 s for it. A run started by `fotografia admin index` does not show in Ajustes. A file that cannot be decoded is marked failed and skipped from then on; storage, disk and shutdown errors are not, and are retried by the next run. `fotografia admin index --retry-failed` clears the failed marks first and tries those files again: use it after installing a tool they needed (for example, on a server that indexed HEIC files before libheif was installed). The command and the server each serialise their own runs, so running both at once repeats some work, harmlessly.

## 4. HTTPS (Caddy)

Add one block; Caddy forwards `text/event-stream` without buffering, so SSE works.

```
fotografia.<domain> {
	reverse_proxy 127.0.0.1:8003
}
```

Reload Caddy and point the DNS record of `fotografia.<domain>` at the VPS.

## 5. GitHub secrets and variable

The CI key of the `deploy` user is shared with the other apps. On this repository, under Settings → Secrets and variables → Actions, create:

| Secret | Value |
|---|---|
| `DEPLOY_HOST` | IP or name of the VPS |
| `DEPLOY_SSH_KEY` | contents of the shared CI private key |
| `DEPLOY_KNOWN_HOSTS` | output of `ssh-keyscan -t ed25519 <vps-ip>` |

And the repository **variable** (not a secret) `PUBLIC_URL`, `https://fotografia.<domain>`. After each deploy, CI calls `$PUBLIC_URL/healthz` through the same path as users (DNS, TLS and Caddy), and the job fails if it does not respond. Without `DEPLOY_HOST` the deploy job does nothing. To require manual approval before each deploy, configure required reviewers on the `production` environment (Settings → Environments).

## 6. Repository rules and auto-merge

In the repository settings: General, Pull Requests: turn on **Allow auto-merge** and **Automatically delete head branches**, allow **merge commits** only. Then Settings, Rules, Rulesets, New ruleset, **Import a ruleset**, and pick `docs/ops/master-ruleset.json`. It requires a pull request and nine checks (backend, lint, zizmor, vuln, web, e2e, build and the two CodeQL `analyze` jobs, pinned to GitHub Actions) on `master`, forbids deleting it and force pushes, and allows merge commits only.

The `automerge` workflow turns on auto-merge for every pull request that is opened or marked ready for review and is not a draft (Dependabot's are left out), and GitHub merges it once the required checks pass. A draft never merges: that is how to hold one back. Every merge to `master` deploys; to keep a manual approval at the deploy step, set required reviewers on the `production` environment (Settings, Environments).

## 7. Check

After the first merge to `master`:

```bash
systemctl status fotografia@production --no-pager
curl -fsS http://127.0.0.1:8003/healthz; echo        # ok
curl -fsS https://fotografia.<domain>/healthz; echo   # ok
```

`scripts/remote-deploy.sh` activates each new release and rolls back on its own to the previous one if `/healthz` does not respond within 10 seconds. If the service does not start, `journalctl -u fotografia@production -n 50 --no-pager` shows the reason.

## 8. Create the admin

Run it as the service user, so the database and its WAL files are not owned by root. The env file is readable by root only, so pass the database path on the command line (the same value as in the env file). The password comes from stdin, never from an argument, and the command refuses a terminal:

```bash
read -rs P && printf '%s' "$P" | sudo -u fotografia env FOTOGRAFIA_DB_PATH=/var/lib/fotografia/production/fotografia.db /opt/fotografia/production/current/fotografia admin set-password; unset P
```

At least 12 characters. Running it again replaces the password and signs out every session.

## 9. Backblaze B2: key, CORS and lifecycle

Follow [b2-setup.md](b2-setup.md): the application key, the CORS rule the browser uploads need, the lifecycle rule, and the one real upload that proves it all.

## 10. Restore the database

Each day the service also copies its newest database backup to the bucket, under `fotografia.app/_backups/` (the newest 30 stay; a failure logs `offsite backup` and is retried hourly). To restore on a new or broken VPS:

1. Stop the service: `systemctl stop fotografia@production`.
2. Download the newest `fotografia.app/_backups/*.db` (names sort by time) from the B2 console, or with `rclone copy`.
3. Put it at `FOTOGRAFIA_DB_PATH` (see section 2), owned by `fotografia`.
4. Run `fotografia admin index` as the service user with the service stopped (see the note on restoring in section 2: the library no longer matches the bucket, and the service purges the trash at start).
5. Start the service: `systemctl start fotografia@production`.
