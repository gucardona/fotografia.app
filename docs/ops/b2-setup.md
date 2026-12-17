# Backblaze B2 setup

One bucket holds the originals. The app reaches it with one application key; the browser sends upload parts to it directly, which is why it needs a CORS rule. Replace `<domain>` with the apps' domain, `<bucket>` with the bucket's name and `<region>` with its region (for example `us-east-005`).

## 1. Application key for the app

Create it in the B2 console (Application Keys, Add a New Application Key), named `fotografia-app`:

- Allow access to the one bucket only, not "All".
- Type of access: Read and Write. This is the known-good setup for S3 clients; it carries more capabilities than the app strictly uses (for example `listBuckets`).
- At minimum the app uses `listFiles`, `readFiles`, `writeFiles` and `deleteFiles` on that bucket. `writeFiles` and `deleteFiles` also cover `fotografia.app/_backups/`, where the app copies its daily database backup and keeps the newest 30; the index and the PC sync skip that prefix. Do not trim the key below these, and do not build a custom key by hand without testing an upload (verify on the real bucket).

B2 shows the key value once. Put it straight into the env file, never in the repository, a chat or a ticket.

## 2. Where the key goes

`/etc/fotografia/production.env` on the VPS, owned by root, mode 600:

```
FOTOGRAFIA_B2_ENDPOINT=https://s3.<region>.backblazeb2.com
FOTOGRAFIA_B2_BUCKET=<bucket>
FOTOGRAFIA_B2_KEY_ID=<application key id>
FOTOGRAFIA_B2_APP_KEY=<application key>
```

All four or none. The service user cannot read the file: systemd loads it as root and starts the app with the variables. `fotografia admin index` runs as the service user, so pass them explicitly, the way [vps-setup.md](vps-setup.md) section 8 passes `FOTOGRAFIA_DB_PATH` (`sudo -u fotografia env FOTOGRAFIA_B2_...=... fotografia admin index`). Without the variables the app runs, and Ajustes says "Armazenamento não configurado".

## 3. CORS rule

The browser sends each upload part with a presigned `PUT` to `https://s3.<region>.backblazeb2.com/<bucket>/...`. Without this rule the upload sheet fails with "O armazenamento não devolveu o ETag". Use custom rules (the console's "share everything with this one origin" is too wide). Apply it with the B2 CLI, which is the primary path: `b2 bucket update --cors-rules "$(cat cors.json)" <bucket> allPrivate` (the flag and argument order are from memory: verify on the real bucket with `b2 bucket update --help`). The console (Buckets, the bucket, CORS Rules) may only offer presets, not custom rules (assumption: verify on the real bucket).

```json
[
  {
    "corsRuleName": "fotografia-upload",
    "allowedOrigins": ["https://fotografia.<domain>"],
    "allowedOperations": ["s3_put"],
    "allowedHeaders": ["content-type"],
    "exposeHeaders": ["ETag"],
    "maxAgeSeconds": 3600
  }
]
```

Only `PUT` is needed: downloads are redirects the browser follows, not CORS requests. `ETag` must be exposed, because the app needs each part's ETag to complete the upload.

## 4. Lifecycle: keep all versions

In the bucket's settings, Lifecycle Settings, choose "Keep all versions of the file (default)". A purge or a folder move deletes objects in the app, but B2 keeps the earlier versions, which is the safety net against a mistake. Do not set "Keep only the last version" or a day limit.

## 5. Encryption

Turn on Default Encryption (SSE-B2) for the bucket. Transport is HTTPS only; the app never uses plain HTTP to B2 in production.

## 6. The PC sync key

The folder sync from the PC uses its own key, named `fotografia-pc-sync`, on the same bucket, with `listFiles`, `readFiles` and `writeFiles` and without `deleteFiles`: a bug or a mistaken sync on the PC cannot delete from the bucket. It never goes on the VPS. [sync.md](sync.md) describes the sync.

Create it with the CLI: `b2 key create --bucket <bucket> fotografia-pc-sync listFiles,readFiles,writeFiles`. UNVERIFIED ASSUMPTION, verify on the real bucket: S3 clients may also need `listAllBucketNames` (rclone often calls ListBuckets). If the first rclone run fails with an access error, add that capability.

Without `deleteFiles` the sync must use `rclone copy`, never `rclone sync` (which deletes at the destination and would fail or half-run). `scripts/sync.ps1` uses `copy`.

## 7. Verify

CORS preflight, from any machine (the VPS has no browser, so the headers are sent by hand). Use an object key that does not exist; the answer to a preflight does not depend on it:

```bash
curl -i -X OPTIONS "https://s3.<region>.backblazeb2.com/<bucket>/2026/preflight-check.jpg?partNumber=1&uploadId=x" \
  -H "Origin: https://fotografia.<domain>" \
  -H "Access-Control-Request-Method: PUT" \
  -H "Access-Control-Request-Headers: content-type"
```

Expect `200`, `Access-Control-Allow-Origin: https://fotografia.<domain>`, `Access-Control-Allow-Methods` including `PUT`, and `Access-Control-Expose-Headers` containing `ETag` (B2 may send the last one only on the real `PUT`; the smoke test below proves it). Repeat with `-H "Origin: https://example.com"`: the `Access-Control-Allow-Origin` header must be absent.

Checklist:

- [ ] The key is limited to the one bucket with the four capabilities.
- [ ] `production.env` is `root:root`, mode 600, with the four variables.
- [ ] The CORS rule is in place and the preflight above answers.
- [ ] Lifecycle is "Keep all versions".
- [ ] After a deploy, Ajustes says "Armazenamento configurado".

## 8. Smoke test with the real bucket

Run by hand once, by Gustavo; not part of CI (CI uses a fake bucket that answers every origin and so does not prove the rule).

1. Open `https://fotografia.<domain>` on the phone and sign in.
2. Tap `+` (Enviar fotos), pick one photo, choose or create a folder, send it.
3. The sheet ends with the file sent, with no "não devolveu o ETag".
4. Open Ajustes (the avatar) and tap "Indexar agora". The counts show with no failures ("0 falhas").
5. Open the Galeria, the folder: the photo is there and opens.
6. If step 3 fails, open the browser's developer tools, Network, and look at the `PUT` to the bucket: a blocked request is CORS (section 3); a 403 is the key (section 1).
