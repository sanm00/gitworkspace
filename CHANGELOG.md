# Changelog

## Unreleased

## v1.4.0 — 2026-12-24

- Added a macOS and Linux release installer with SHA-256 verification.
- Added `gws skill install DIR` to install the bundled git-workspace skill offline, with JSON output and opt-in replacement via `--force`.

## v1.3.0 — 2026-12-21

- Native Go SDK for workspace management, batch delivery and job recovery.
- Cleanup protects both the SDK checkout and the calling process’s working directory.

## v1.2.0 — 2026-12-21

- JSON v4 adds structured path, diff, log and version output, capability flags and file statistics.

## v1.1.0 — 2026-12-18

- Added `open`, `st`, short flags, workspace-based recovery commands and optional Bash/Zsh integration.
- Added local `sync` with isolated replay, conflict recovery and a saved pre-sync reference.
- The compact workspace list shows original names and active jobs. Use `ls -v` for IDs and historical jobs.
- Protected the current working directory and required an explicit finish target after a delivery to another branch.
- Added commit subjects during review, interactive finish approval, untracked file previews and ignored-file cleanup hints.

## v1.0.0 — 2026-12-17

Earlier clients use a different workflow and
state format. Check `gws capabilities --json` before connecting an automation.

### Added

- Workspaces pinned to a commit, with separate working directories and indexes.
- Ordered delivery from multiple workspaces through an isolated integration
  worktree. Conflicts can be resolved there before publishing the batch.
- Linear replay, fast-forward-only delivery and a staging mode that creates no
  commits. Staged batches support verification against a later user commit.
- Target checks for occupied branches, local files, and hidden index changes.
- Per-command help, actionable error hints, and a JSON v3 development interface.
- `apply --abort JOB --keep-integration` preserves unpublished manual work
  and private refs while releasing the active job.
- Read-only diagnostics for incomplete records and interrupted publications.

### Fixed

- Reject ambiguous branch spellings and recheck delivery dependencies before
  each publication, including resumed jobs.
- Detect unsigned candidates when Git requires verified merges. Distinguish
  rejected writes from uncertain results and confirmed publications.
- Protect locked worktrees and recover interrupted cleanup. GC can reclaim
  verified, unchanged worktrees left by failed integrations.
- Reject missing commit messages before staging files or creating commits.

### Compatibility

- The new CLI uses state format v2. It does not migrate v1 workspaces.
  Finish or preserve outstanding work using the matching client before switching.
  Use an independent clone for evaluation.
- Automation must handle pending jobs and review requests. A successful preview
  or staged result does not confirm delivery.
