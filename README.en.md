# gws · Git Workspace

[![CI](https://github.com/sanm00/gitworkspace/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sanm00/gitworkspace/actions/workflows/ci.yml)
[![Go 1.25+](https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![macOS and Linux](https://img.shields.io/badge/platform-macOS%20%7C%20Linux-555)](#installation)
[![MIT License](https://img.shields.io/badge/license-MIT-green)](LICENSE)

[简体中文](README.md) · **English** · [Workflow guide (中文)](docs/usage.zh.md) · [Documentation](docs/README.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md)

Develop tasks in separate Git worktrees, then deliver the selected work to one local branch. Start multiple tasks at the same commit while you keep working in your original checkout. Use `--stage` to review the combined diff and decide when to commit.

[**Download v1.4.0 for macOS and Linux**](https://github.com/sanm00/gitworkspace/releases/tag/v1.4.0).

## Installation

Choose one way to install `gws`, then optionally install the agent skill. Workspaces require Git. We recommend Git 2.38+ and a configured Git identity.

**v1.4.0** and later include the `git-workspace` skill.

### Use go install (recommended)

With Go 1.25+, install or update to the latest stable release.

```sh
go install github.com/sanm00/gitworkspace/cmd/gws@latest
```

To try the latest code on the main branch, use this command instead.

```sh
go install github.com/sanm00/gitworkspace/cmd/gws@main
```

To pin a release, replace `@latest` with a tag such as `@v1.4.0`. Go installs the binary in the directory printed by `go env GOBIN`, defaulting to `$(go env GOPATH)/bin` when unset. Add that directory to the `PATH` used by your shell and agent.

### Install a prebuilt binary with curl

Available for macOS and Linux on amd64 and arm64. This method requires curl, tar and either sha256sum or shasum. Go is optional.

```sh
curl -fsSL https://raw.githubusercontent.com/sanm00/gitworkspace/main/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
```

The installer downloads the latest stable release from GitHub Releases, checks the SHA-256 and binary version, then installs to `~/.local/bin/gws`. Set `GWS_INSTALL_DIR` (binary directory) or `GWS_VERSION` (full release tag) before `sh` on the right side of the pipe to override the defaults. The installer leaves shell configuration unchanged. The `export` above applies only to the current shell.

### Install from source

Use Go 1.25+ at the root of the checkout containing this README. You can also run `make install` to install to the same directory.

```sh
go install ./cmd/gws
```

To try the local build in the current shell, build into the project's `bin/` directory. If Make is unavailable, replace `make build` with `go build -trimpath -o bin/gws ./cmd/gws`.

```sh
make build
export PATH="$PWD/bin:$PATH"
```

### Verify the installation

```sh
command -v gws
gws --version
gws --help
```

### Install the agent skill with gws (optional)

Run `gws capabilities --json` and check that `data.skill_install` is `true`. Pass the agent's **skills root directory**. gws creates the subdirectory and writes `git-workspace/SKILL.md`.

```sh
gws skill install "$HOME/.agents/skills"
```

| Use case | Command |
|---|---|
| Specify the root with `--dir` | `gws skill install --dir "$HOME/.agents/skills"` |
| Install in the current project | `gws skill install .agents/skills` |
| Replace an existing file after review | `gws skill install "$HOME/.agents/skills" --force` |
| Get [JSON installation results](docs/json.zh.md) | `gws skill install "$HOME/.agents/skills" --json` |

The binary includes the skill, so installation works offline and outside a Git checkout. Rerun the command after upgrading gws. Identical files are left untouched. Review local edits before using `--force` to replace a different file. Reload skills in your agent after installing or updating.

## Daily shortcuts

The commands below require gws v1.1.0 or later.
Run `eval "$(gws init zsh)"` after `compinit` in Zsh or `eval "$(gws init bash)"` in Bash. Replace `init` with `completion` to load only tab completion.

```sh
gws new login            # Create and enter a new workspace
gws                      # List tasks, with * at the current workspace
gws status               # Check changes and ignored paths blocking cleanup
# Edit and test your changes
gws diff --stat          # Includes an untracked file list
git add -p
git commit -m "Fix login"
gws finish               # Review, deliver and return after cleanup
```

- `gws new login` always creates a workspace. Use `gws use login` to resume an existing task.
- With shell integration, interactive `new` and `use` change directories in the current shell. Use `cd -` to switch back. Plain `gws finish` returns to the previous checkout when the entered workspace is removed.
- Without integration, use `exit` to leave the subshell before running `gws finish login`. Inside the workspace, finish delivers and defers cleanup. Leave it and run `gws rm login`. Forced removal also protects the current directory.
- Git and IDE commits need review. Interactive `apply` and `finish` show commit subjects and require a positive answer. Scripts require an explicitly reviewed `--accept-plan HASH`. When a previous delivery used another target, choose the target explicitly or use `rm` for cleanup alone.
- `gws ls -v` includes IDs, job history and target checks. `gws open login` launches `code` or the executable named by `GWS_EDITOR`.
- Without a workspace name, `gws verify`, `gws continue` and `gws abort` select a job for the current workspace or delivery checkout. Only the primary checkout searches the entire repository for a unique match. Actions affect the whole batch. For multiple matches, specify the full job ID with `gws apply --continue JOB` or its equivalent.
- Try `gws new fix -b release -n` to stay in place, `gws apply api docs -t main -s -n` for a staging preview, or `gws finish fix -t release` to select a target. `gws commit -am MESSAGE` includes new files.

### Sync from the local target

Use `gws sync login` or run `gws sync` inside a clean writable workspace with a default branch and no active deliveries. The branch must still contain the base. Sync replays outstanding commits in an isolated checkout and updates only the workspace. It does not fetch. After sync, `log` and `diff` use the new base and `show` retains the initial commit.

Stage conflict resolutions in the reported directory, then return and run `gws sync login --continue`. Before publication, use `gws sync login --abort` to stop. Add `--keep-integration` to retain manual edits. Once publication starts, use `--continue` to verify and finish. Old tips under `refs/gws/recovery/` and explicitly retained sync directories remain until manually removed.

Sync pauses before writing if it could remove your current directory or expose an ignored file as untracked. Return to the workspace root or move the reported file to safety, then run `gws sync --continue`. You can also retry after fixing a rejected commit hook if the temporary checkout is unchanged. Use `gws doctor` to locate temporary checkouts left after a successful sync and `gws gc` to clean them up after verification.

## Try two workspaces

This example creates a temporary repository, prints its path and leaves it available for inspection. The subshell returns you to your original directory.

```sh
(
  set -eu
  demo=$(mktemp -d "${TMPDIR:-/tmp}/gws.XXXXXXXX")
  cd "$demo"
  pwd
  git init -q -b main
  git commit --allow-empty -qm "Start demo"
  base=$(git rev-parse HEAD)

  for task in api docs; do
    gws new "$task" --base "$base" --no-enter
    (
      cd "$(gws path "$task")"
      echo "$task" > "$task.txt"
      gws commit -a -m "Add $task"
    )
  done

  gws apply api docs --into main --stage --dry-run
  gws apply api docs --into main --stage
  git diff --cached --stat
  test "$(git rev-parse HEAD)" = "$base"
)
```

Expect both files in the index and an unchanged `main` HEAD. In the printed directory, review `git diff --cached`. To finish, commit the batch yourself and run `gws apply --continue JOB` with the job ID from `gws ls`.

## Everyday workflow

Suppose you are partway through work on branch `a` and need a separate fix on local branch `b`. Both branches have commits. The new workspaces start from committed files and have independent indexes.

```sh
gws new fix-b --base b --no-enter
gws new feature-a --no-enter
gws ls
gws path fix-b
gws path feature-a
```

Without shell integration, use `gws use fix-b` to enter an interactive shell. Edit and test your changes there. Check `gws diff --stat` and `git status --short`. Stage the intended files, then run `gws commit -m "Fix login"` and `exit`. Repeat for the other workspace. The `-a` option stages all changes, including new files. Use `-m=--text` for a message starting with `--`.

```sh
gws apply fix-b --dry-run
gws apply fix-b
gws apply feature-a
```

An unoccupied branch can advance without switching your original checkout. If a target checkout has local tracked edits, the job waits. Save your changes at your own pace, then run `gws apply --continue JOB`. Use `gws finish feature-a` for single-workspace delivery followed by cleanup.

### Choose a delivery strategy

| Command | Effect |
|---|---|
| `gws apply api docs --into main` | Reuse commits where possible and replay divergent commits in order. Replay changes commit IDs. No extra merge commit. |
| `gws apply api --into main --ff-only` | Advance along an existing commit chain or stop. |
| `gws apply api docs --into main --stage` | Stage the combined changes in a checked-out target. The operation creates no commits. |

Start from clean, committed workspaces. Match the exact case of the target branch. Branches with ambiguous case variants are rejected. When using a commit ID or a managed branch as a base, specify a local branch with `--into`. Review dependencies before deciding the order of the sources.

### Review, recovery and cleanup

- Use `gws show ID`, `gws status ID` and `gws log ID` to inspect a workspace. Names must be unique when used in place of IDs.
- After staging, inspect the target checkout with `git diff --cached`. Use `gws apply --verify JOB` to check the batch. A single reachable commit with the exact expected tree and original target as its only parent allows confirmation with `--continue JOB`.
- Resolve conflicts in the reported integration worktree, stage the resolved files and continue the job. If you finish inside the integration worktree, leave it and run `gws gc` to clean it up. Before publication, `gws apply --abort JOB` stops a job when it can safely preserve your work. After staging, abort only closes tracking.
- To close an unpublished job and preserve a manual resolution, run `gws apply --abort JOB --keep-integration`. The worktree and its private refs remain available. Find the path with `gws doctor`. GC skips it and a new job will not import the changes automatically.
- A rejected update with a verified unchanged target leaves a pending job. For interrupted publication, use `gws doctor` and then `gws apply --continue JOB` to verify the result. This step only records a completed write or returns an unchanged job to pending. A second explicit request is required to retry. Unknown results block delivery to affected branches.
- Doctor lists unreadable records alongside valid ones. Preserve the metadata and consult your backups. GC rechecks worktree ownership and contents before removing failed integrations.
- Use `gws rm ID` for each workspace after confirmed batch delivery. `--force` can discard local files and unpublished work. Check `gws doctor` and `gws gc --dry-run` before cleanup. For uncertain publication results, preserve the checkout and verify the branch before retrying.

### Automation

Use `gws capabilities --json` to check available features and `gws help apply` for syntax. Read the exit status and `data.state` or `error.code`. Only `applied` and `already_applied` confirm delivery. Show `error.message` and `error.details.hint` to users. JSON v4 returns objects for path, diff and log. Read `.data.worktree_path`, `.data.files` and `.data.commits` respectively. See the [JSON reference](docs/json.zh.md).

A preview can return `review_required` for commits made outside gws. Review the target, commits and order before supplying the full `plan_digest` to `--accept-plan`. A revised job may require fresh approval. Never approve a digest automatically.

### Boundaries

State lives under the common Git directory in `gws/` and under `refs/gws/`. Worktrees share refs, configuration and hooks. Even previews can run hooks. Locks coordinate gws processes only. External writes or interruption may require manual recovery.

Use ordinary, full repositories. Sparse checkouts, submodules, filters and line-ending conversions can block verification. Snapshot creation, automatic synchronization and remote publishing are outside the current release scope.

## Go SDK

Import `github.com/sanm00/gitworkspace/sdk` to manage workspaces and deliveries in process. Git is required on PATH. Run `go get github.com/sanm00/gitworkspace/sdk@v1.4.0` in your module. See the [examples](https://github.com/sanm00/gitworkspace/blob/v1.4.0/sdk/client_test.go).

## Development and community

Use `go run ./cmd/gws --help` for local edits and `make check` to run the checks, including the Python CLI tests. See the [test index](docs/testing.md), [Contributing](CONTRIBUTING.md), [Code of Conduct](CODE_OF_CONDUCT.md), [Security](SECURITY.md), [Release guide](docs/releasing.md) and the [design and acceptance criteria in Chinese](docs/design.zh.md).

Distributed under the [MIT license](LICENSE).
