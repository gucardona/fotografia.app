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
  [string]$BackupDir = (Join-Path (Split-Path -Parent $Local) ('Fotos-sync-backup\' + (Get-Date -Format 'yyyy-MM-dd'))),
  [switch]$DryRun
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$script:logFile = $null

# Prints and, once the log file is known, appends to it, so refusals survive a Task Scheduler run.
function Log([string]$Message) {
  $line = '{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Message
  Write-Output $line
  if ($script:logFile) { try { Add-Content -LiteralPath $script:logFile -Value $line } catch { } }
}

# Flags, each with its reason:
#  --update            skip files that are newer at the destination (the newer edit wins).
#  --fast-list         one big listing instead of one per folder: fewer B2 transactions.
#  --transfers 4 / --checkers 8   gentle on the home connection and on B2.
#  --min-age 2m        skip files modified in the last 2 minutes (Lightroom or a copy may still be writing).
#  --exclude ...       Windows and Lightroom junk, partial files and catalog files (.lrcat and its
#                      -wal/-shm/.lock): a catalog uploaded while open is corrupt. Keep it outside D:\Fotos.
#                      /Lightroom/** and /Scripts/** (leading slash: only at the bucket root) are what backup-b2.bat
#                      puts in the same bucket; the download must not bring them into D:\Fotos.
#  --backup-dir        download direction only: a newer bucket copy replacing a PC file moves the PC
#                      version here (outside Local) instead of losing it.
#  Case: NTFS ignores case, the bucket does not. A PC folder "Foo" and "foo" are one folder to
#  Windows but two prefixes in B2, and the app refuses upload keys that differ only in case.
#  No case flag is used (rclone's case options are not trusted blind): known gap, see docs/ops/sync.md.
$Excludes = @(
  'Thumbs.db', 'desktop.ini', '.DS_Store', '*.lrdata/**', '*.lrcat-journal',
  '*.lrcat', '*.lrcat-wal', '*.lrcat-shm', '*.lrcat.lock',
  '$RECYCLE.BIN/**', 'System Volume Information/**', '*.partial', '*.tmp',
  '/Lightroom/**', '/Scripts/**', '/fotografia.app/**'
)

function Invoke-Copy([string]$From, [string]$To, [string]$LogFile, [string]$Backup = '') {
  $a = @('copy', $From, $To, '--update', '--fast-list', '--transfers', '4', '--checkers', '8',
    '--min-age', '2m', '--log-file', $LogFile, '--log-level', 'INFO')
  foreach ($e in $Excludes) { $a += @('--exclude', $e) }
  if ($DryRun) { $a += '--dry-run' }
  if ($Backup) { $a += @('--backup-dir', $Backup) }
  Log "rclone copy $From -> $To"
  & rclone @a
  $script:code = $LASTEXITCODE
  Log "rclone exit code $script:code"
}

# Functions print log lines to the output stream, so the exit code travels in $script:exitCode.
function Invoke-Sync {
  New-Item -ItemType Directory -Force -Path $LogDir | Out-Null
  $script:logFile = Join-Path $LogDir ('sync-{0}.log' -f (Get-Date -Format 'yyyy-MM-dd'))
  if (-not (Get-Command rclone -ErrorAction SilentlyContinue)) {
    throw 'rclone not found on PATH. Install it first (docs/ops/sync.md).'
  }
  if (-not (Test-Path -LiteralPath $Local -PathType Container)) {
    throw "$Local does not exist. Is the SSD plugged in?"
  }
  if (-not (Get-ChildItem -LiteralPath $Local -Force | Select-Object -First 1)) {
    throw "$Local is empty. Stopping: a missing drive must not look like an empty folder."
  }
  $logFile = $script:logFile
  $localFull = [System.IO.Path]::GetFullPath($Local).TrimEnd('\', '/')
  $backupFull = [System.IO.Path]::GetFullPath($BackupDir)
  if ($backupFull.StartsWith($localFull + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase) -or $backupFull -eq $localFull) {
    throw "BackupDir $BackupDir must be outside $Local."
  }

  # An exclusive file handle is the lock: Windows frees it if the script dies, so it never goes stale.
  try {
    $lock = [System.IO.File]::Open((Join-Path $LogDir 'sync.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
  } catch [System.IO.IOException] {
    Log 'Another sync is running. Nothing to do.'
    $script:exitCode = 0
    return
  }
  try {
    # Both directions always run; the worst exit code is returned.
    Invoke-Copy $Local $Remote $logFile
    $up = $script:code
    Invoke-Copy $Remote $Local $logFile $BackupDir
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
