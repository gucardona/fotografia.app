# AGENTS.md

fotografia.app: Gustavo's personal photo app on Backblaze B2. It follows the app standard of gastos.app (`gucardona:app-standard`).

Two plugins are on in this repo (see `.claude/settings.json`): **superpowers** for the process (design doc, plan, tests first, verification, review) and **ponytail** for the size of each change.

The design is in `docs/superpowers/specs/`. Every change starts from an issue and ends in a PR that says `Closes #N`; merge only after green CI and Gustavo's ok (merge to `master` deploys).
