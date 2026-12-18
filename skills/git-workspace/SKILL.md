---
name: git-workspace
description: 使用 gws 管理 Git 工作空间。当用户要求“新建工作空间”“在已有空间继续开发”“给多个任务分配独立目录”“同步工作空间”或“把空间的修改交付到指定分支”时使用。适用于已使用或明确要求使用 gws 的项目。
---

# Git 工作空间管理

依赖 Git 和 `gws`。在用户指定的项目目录执行命令。按请求选择下面的操作，只查询时不创建空间，只开发时不自动交付。

## 选择工作空间

| 用户需求 | 命令 |
|---|---|
| 列出空间、查找任务 | `gws ls --json` |
| 查看当前空间 | `gws status --json` |
| 查看指定空间 | `gws status "$id" --json` |
| 获取工作目录 | `gws path "$id"` |
| 排查交付任务或异常记录 | `gws doctor --json` |

- 名称唯一时可直接使用。重名时按路径、基线和目标分支核对，仍有歧义就列出候选，不默认选第一项。
- 下文 `$id` 为完整空间 ID，`$target` 为本地目标分支，`$job` 为交付任务 ID。使用实际值替换，调用之间不依赖 Shell 变量或当前目录延续。
- JSON 输出结合退出码、`data` 和 `error.code` 判断。需要核对当前版本支持的功能时运行 `gws capabilities --json`。

## 新建或继续开发

**已有任务直接复用。`gws new` 每次都会新建空间。** 从当前分支创建，或按用户指定的基线创建，二选一。

```sh
gws new login --no-enter --json
gws new hotfix --base release --no-enter --json
```

1. 新建时读取 `data.id` 和 `data.worktree_path`。继续已有任务时用 `gws path "$id"` 获取路径。
2. 将编辑、构建、测试和 Git 命令的工作目录设为该路径。用 `git rev-parse --show-toplevel` 核对位置。非交互调用无需 `gws use`。
3. 用 `git status --short` 和 `gws diff --stat` 检查文件，按项目约定测试。原目录未提交的修改留在原处。
4. 需要提交时，用 `git add -- 文件路径` 选择本次文件，核对 `git diff --cached` 后执行 `gws commit -m "提交说明" --json`。保护已有暂存内容。`gws commit -a` 会暂存全部修改，包括未被忽略的新文件。

## 多任务并行开发

需要多个空间从同一提交开始时，只解析一次基线。以下示例从本地 `main` 创建两个空间。

```sh
base=$(git rev-parse --verify 'refs/heads/main^{commit}') || exit 1
gws new api --base "$base" --no-enter --json
gws new frontend --base "$base" --no-enter --json
```

记录每个任务的空间 ID、目录和负责范围。各 Agent 在分配的目录里工作，由负责整合的一方统一交付。以提交 ID 为基线时没有默认目标，交付需明确指定 `--into`。

## 同步本地目标

空间可写、干净、有默认目标且无活动交付时，执行 `gws sync "$id" --json`。同步会将未交付的提交重放到最新本地目标，可能改变提交 ID，不会拉取远端。

发生冲突时，在返回的 `integration_path` 解决冲突并暂存，再回原目录执行 `gws sync "$id" --continue --json`。写入开始前可按用户要求执行 `gws sync "$id" --abort --json`。需要保留人工修改时追加 `--keep-integration`。

## 交付与清理

从原目录执行。先用 `gws status "$id" --json` 和 `gws log "$id" --json` 核对来源、目标、提交范围和已有任务。

| 用户需求 | 命令 |
|---|---|
| 仅预演 | `gws apply "$id" --into "$target" --dry-run --json` |
| 交付并保留空间 | `gws apply "$id" --into "$target" --json` |
| 合并多个空间，留给用户审核 | `gws apply "$id1" "$id2" --into "$target" --stage --json` |
| 交付并清理单个空间 | `gws finish "$id" --into "$target" --json` |
| 只清理已交付空间 | `gws rm "$id" --json` |

- 批量交付按依赖顺序列出空间。预演时保留相同的源、顺序、目标和策略，追加 `--dry-run`。仅允许快进时使用 `--ff-only`，不能与 `--stage` 同用。
- `--stage` 要求目标分支已有独立检出。在目标目录检查 `git diff --cached`。用户要求自行审核时，停在暂存状态，报告目标路径和任务 ID。
- **只有 `applied` 和 `already_applied` 表示交付已确认。** 退出码为零也可能表示预演、等待审核、仅暂存或无变更。

## 审核与异常恢复

从 `data.job_id` 或 `error.details.job_id` 取得交付任务 ID。恢复操作影响整批空间。同步冲突使用上面的 `gws sync` 命令。

| 状态或错误 | 处理 |
|---|---|
| `review_required`、`source_review_required`、`plan_changed` | 展示提交标题、ID、顺序、目标和策略。用户批准当前计划后才传入完整的 `--accept-plan` 摘要。计划变化后重新审核 |
| `target_dirty`、`pending` | 保留目标修改。阻塞解除后用 `gws apply --continue "$job" --json` 恢复。预演未生成任务时重新预演 |
| `merge_conflict` | 在返回的集成目录解决冲突并暂存，回原目录继续原任务 |
| `staged` | 目标以原提交为唯一父提交、整批内容一次提交后，用 `gws apply --verify "$job" --json` 核对。`data.verification` 为 `exact` 后再继续确认 |
| `finish_cleanup_failed` | 已交付。用 `gws status` 和空间内的 `git status --ignored` 检查保留文件，避免重复交付 |
| `recovery_required` | 保留现场，先运行 `gws doctor --json`。核对结果前不要重复写入、重置或强制清理 |

用户要求中止交付时，用 `gws apply --abort "$job" --json`。已暂存的任务只会停止跟踪，目标文件保持原样。不要手工删除 Git 公共目录下的 `gws/` 或 `refs/gws/` 中的保护引用。

## 结果反馈

简要说明实际操作的空间、目录、修改和测试结果。涉及交付时补充目标分支、状态和清理结果。任务未完成时，给出任务 ID、阻塞原因和可直接执行的下一条命令。
