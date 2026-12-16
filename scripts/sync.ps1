<#
.SYNOPSIS
  Additive two-way copy between the photo SSD and the B2 bucket, via rclone.
.DESCRIPTION
  Runs `rclone copy <Local> <Remote> --update`, then `rclone copy <Remote> <Local> --update`.
  It never deletes, renames or moves: only `copy`. The PC key has no deleteFiles either, so a
  mistake fails instead of deleting. The rclone remote is set up with `rclone config`, outside
  this repo; no key or secret belongs in this file. See docs/ops/sync.md.
  Exit code: 0 both directions ok, otherwise the worst rclone exit code (or 1 for a refusal).
#>
[CmdletBinding()]
param(
  [string]$Local = 'D:\Fotos',
  [string]$Remote = 'b2:gustavo-fotos',
  [string]$LogDir = (Join-Path $env:LOCALAPPDATA 'fotografia-sync\logs'),
  [switch]$DryRun,
  [string[]]$ExtraArgs = @()
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Log([string]$Message) {
  Write-Output ('{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Message)
}

# Refuses any extra argument that could delete, rename, move or turn copy into a mirror.
# Deliberately broad: it also rejects harmless words such as --ignore-case-sync.
function Test-ExtraArgs([string[]]$Args_) {
  foreach ($a in $Args_) {
    if ($a -match '(?i)delete|sync|move|purge|cleanup|rmdir|dedupe|rename') {
      throw "Refused: extra argument '$a' could delete or rename. This script only copies."
    }
  }
}

# Flags, each with its reason:
#  --update            skip files that are newer at the destination (the newer edit wins).
#  --fast-list         one big listing instead of one per folder: fewer B2 transactions.
#  --transfers 4 / --checkers 8   gentle on the home connection and on B2.
#  --min-age 2m        skip files modified in the last 2 minutes (Lightroom or a copy may still be writing).
#  --exclude ...       Windows and Lightroom junk and partial files. Catalogs (.lrcat) are NOT
#                      excluded: keep the catalog outside D:\Fotos, so it never travels.
#  Case: NTFS ignores case, the bucket does not. A PC folder "Foo" and "foo" are one folder to
#  Windows but two prefixes in B2, and the app refuses upload keys that differ only in case.
#  No case flag is used (rclone's case options are not trusted blind): known gap, see docs/ops/sync.md.
$Excludes = @(
  'Thumbs.db', 'desktop.ini', '.DS_Store', '*.lrdata/**', '*.lrcat-journal',
  '$RECYCLE.BIN/**', 'System Volume Information/**', '*.partial', '*.tmp'
)

function Invoke-Copy([string]$From, [string]$To, [string]$LogFile) {
  $a = @('copy', $From, $To, '--update', '--fast-list', '--transfers', '4', '--checkers', '8',
    '--min-age', '2m', '--log-file', $LogFile, '--log-level', 'INFO')
  foreach ($e in $Excludes) { $a += @('--exclude', $e) }
  if ($DryRun) { $a += '--dry-run' }
  $a += $ExtraArgs
  Log "rclone copy $From -> $To"
  & rclone @a
  $script:code = $LASTEXITCODE
  Log "rclone exit code $script:code"
}

# Functions print log lines to the output stream, so the exit code travels in $script:exitCode.
function Invoke-Sync {
  Test-ExtraArgs $ExtraArgs
  if (-not (Get-Command rclone -ErrorAction SilentlyContinue)) {
    throw 'rclone not found on PATH. Install it first (docs/ops/sync.md).'
  }
  if (-not (Test-Path -LiteralPath $Local -PathType Container)) {
    throw "$Local does not exist. Is the SSD plugged in?"
  }
  if (-not (Get-ChildItem -LiteralPath $Local -Force | Select-Object -First 1)) {
    throw "$Local is empty. Stopping: a missing drive must not look like an empty folder."
  }
  New-Item -ItemType Directory -Force -Path $LogDir | Out-Null
  $logFile = Join-Path $LogDir ('sync-{0}.log' -f (Get-Date -Format 'yyyy-MM-dd'))

  # An exclusive file handle is the lock: Windows frees it if the script dies, so it never goes stale.
  try {
    $lock = [System.IO.File]::Open((Join-Path $LogDir 'sync.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
  } catch {
    Log 'Another sync is running. Nothing to do.'
    $script:exitCode = 0
    return
  }
  try {
    # Both directions always run; the worst exit code is returned.
    Invoke-Copy $Local $Remote $logFile
    $up = $script:code
    Invoke-Copy $Remote $Local $logFile
    $down = $script:code
    Log ("done: upload=$up download=$down log=$logFile" + $(if ($DryRun) { ' (dry run)' } else { '' }))
    $script:exitCode = [Math]::Max($up, $down)
  } finally {
    $lock.Dispose()
  }
}

# `. .\sync.ps1` (dot-sourcing) only loads the functions, for testing.
if ($MyInvocation.InvocationName -ne '.') {
  $script:exitCode = 0
  try { Invoke-Sync; exit $script:exitCode } catch { Log "ERROR: $($_.Exception.Message)"; exit 1 }
}
