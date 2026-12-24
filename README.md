# gws · Git Workspace

[![CI](https://github.com/sanm00/gitworkspace/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sanm00/gitworkspace/actions/workflows/ci.yml)
[![Go 1.25+](https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![支持 macOS 和 Linux](https://img.shields.io/badge/platform-macOS%20%7C%20Linux-555)](#安装)
[![MIT 许可证](https://img.shields.io/badge/license-MIT-green)](LICENSE)

**简体中文** · [English](README.en.md) · [日常开发使用手册](docs/usage.zh.md) · [文档索引](docs/README.md) · [贡献指南](CONTRIBUTING.md) · [更新日志](CHANGELOG.md)

用 Git worktree 并行开发多个任务，再把选定的修改一次交付到一个本地分支。你可以让两个任务从同一提交出发，继续在原目录工作，最后用 `--stage` 在目标目录审核整批差异，自己决定何时提交。

[**v1.4.0 下载**](https://github.com/sanm00/gitworkspace/releases/tag/v1.4.0) · 支持 macOS 和 Linux。

## 安装

先任选一种方式安装 `gws`，再按需安装 Agent Skill。使用工作空间需要 Git，建议使用 Git 2.38+ 并配置提交身份。

从 **v1.4.0** 起，gws 内置了 `git-workspace` Skill。

### 使用 go install（推荐）

已有 Go 1.25+ 时，直接安装或更新到最新正式版。

```sh
go install github.com/sanm00/gitworkspace/cmd/gws@latest
```

要试用主分支的最新代码，改用下面的命令。

```sh
go install github.com/sanm00/gitworkspace/cmd/gws@main
```

需要固定版本时，将 `@latest` 换成发布标签，如 `@v1.4.0`。Go 将程序安装到 `go env GOBIN` 指定的目录，未设置时默认为 `$(go env GOPATH)/bin`。请将该目录加入终端和 Agent 的 `PATH`。

### 使用 curl 安装预编译版本

适用于 macOS 和 Linux 的 amd64、arm64 平台，无需 Go。需要 curl、tar 和 sha256sum 或 shasum。

```sh
curl -fsSL https://raw.githubusercontent.com/sanm00/gitworkspace/main/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
```

脚本从 GitHub Releases 下载最新正式版，核对 SHA-256 和版本后安装到 `~/.local/bin/gws`。可在管道右侧的 `sh` 前设置 `GWS_INSTALL_DIR`（安装目录）和 `GWS_VERSION`（完整发布标签）。脚本不修改 Shell 配置，上面的 `export` 只对当前终端生效。

### 从本地源码安装

在包含这份 README 的项目根目录使用 Go 1.25+ 安装当前代码。也可用 `make install` 安装到同一目录。

```sh
go install ./cmd/gws
```

只想在当前终端试用时，可构建到项目的 `bin/` 目录。没有 Make 时，用 `go build -trimpath -o bin/gws ./cmd/gws` 替代 `make build`。

```sh
make build
export PATH="$PWD/bin:$PATH"
```

### 验证安装

```sh
command -v gws
gws --version
gws --help
```

### 用 gws 安装 Agent Skill（可选）

先用 `gws capabilities --json` 确认 `data.skill_install` 为 `true`。将 Agent 的 **Skills 根目录** 作为参数传入，gws 会自动创建子目录并写入 `git-workspace/SKILL.md`。

```sh
gws skill install "$HOME/.agents/skills"
```

| 用途 | 命令 |
|---|---|
| 用 `--dir` 显式指定根目录 | `gws skill install --dir "$HOME/.agents/skills"` |
| 安装到当前项目 | `gws skill install .agents/skills` |
| 确认替换已有内容 | `gws skill install "$HOME/.agents/skills" --force` |
| 获取 [JSON 安装结果](docs/json.zh.md) | `gws skill install "$HOME/.agents/skills" --json` |

Skill 内置于 gws，安装时无需联网或进入 Git 仓库。升级 gws 后可重新运行安装命令。内容相同时不会重写，内容不同时默认保留已有文件。使用 `--force` 前请检查本地修改。安装或更新后，让 Agent 重新加载 Skills。

## 每天用的几个命令

下面的命令需要 gws v1.1.0 或更高版本。

在 Zsh 里执行一次 `eval "$(gws init zsh)"`，Bash 使用 `eval "$(gws init bash)"`。它只影响当前终端。想长期使用时，将对应命令放到 Shell 配置里，Zsh 放在 `compinit` 之后。只想补全命令、工作空间、分支和任务 ID 时，将 `init` 换成 `completion`。

```sh
gws new login            # 新建并进入工作空间
gws                      # 查看任务，* 标记当前位置
gws status               # 本地状态、交付记录、影响清理的忽略文件
# 编辑并测试代码
gws diff --stat          # 同时列出未跟踪文件
git add -p
git commit -m "修复登录"
gws finish               # 审核提交，交付并返回进入空间前的目录
```

- `gws new login` 每次都新建空间。继续已有任务用 `gws use login`。
- 加载 `init` 后，交互式 `new` 和 `use` 在当前终端切换目录。用 `cd -` 返回上一个目录。在刚进入的空间执行不带参数的 `finish`，清理成功后返回原目录。保留空间时会回到空间内。
- 没有加载 `init` 时，默认打开子 Shell。用 `exit` 回到原目录再执行 `gws finish login`。在空间内直接执行 `finish` 会交付并保留当前目录，离开后用 `gws rm login` 清理。即使加 `--force` 也不能移除所在空间。
- 普通 Git 或 IDE 的提交会显示标题和提交 ID，交互式 `apply` 与 `finish` 默认拒绝，输入 `y` 才同意。非交互模式需人工核对后传入 `--accept-plan HASH`。已经交付到其他分支时，`finish` 要求明确指定目标。只清理请用 `rm`。
- `gws ls -v` 显示完整 ID、历史任务并检查目标。`gws open login` 使用 `code` 打开目录，可将 `GWS_EDITOR` 设置为其他可执行文件路径。
- 不指定空间名时，`gws verify`、`gws continue`、`gws abort` 只匹配当前开发空间或交付集成目录对应的任务。只有主检出会在整个仓库内查找唯一匹配项。也可写 `gws continue login`。操作会作用于整批空间，存在多个候选时需用 `gws apply --continue JOB` 等完整命令。

| 常用写法 | 完整写法 |
|---|---|
| `gws new fix -b release -n` | `gws new fix --base release --no-enter` |
| `gws commit -am "修复"` | `gws commit -a -m "修复"`，包括未跟踪的新文件 |
| `gws apply api docs -t main -s -n` | `gws apply api docs --into main --stage --dry-run` |
| `gws finish fix -t release` | `gws finish fix --into release` |

### 同步最新本地目标

在干净、无活动交付的开发空间内执行 `gws sync`，也可在原检出执行 `gws sync login`。它要求默认目标存在且仍包含原基线。同步会在独立目录重放未交付的提交，只更新开发空间。同步不从远程拉取。成功后 `log` 和 `diff` 使用新的任务起点，`show` 仍显示初始基线。

冲突时，进入提示中的目录解决冲突并执行 `git add`，回到原检出运行 `gws sync login --continue`。写入开始前可以 `gws sync login --abort`。如需保留人工修改，加 `--keep-integration`。开始写入后用 `--continue` 核对并完成。同步前的提交由 `refs/gws/recovery/` 下的引用保留，当前版本不会自动清理这些引用或主动保留的同步目录。

如果同步可能删除当前目录，或让已忽略的文件变成未跟踪文件，gws 会在写入前暂停。回到空间根目录或移走提示的文件后，用 `gws sync --continue` 重试。提交钩子拒绝重放时，修复钩子并确认临时目录内容未变后也可重试。同步成功后遗留的临时目录可用 `gws doctor` 检查，确认后用 `gws gc` 清理。

## 快速体验

下面的示例在临时仓库中从同一个提交创建两个空间。它只在该仓库里创建示例提交，退出后回到原目录。第一行输出是临时仓库的路径，示例将保留它供检查。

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

预期看到 `api.txt` 和 `docs.txt` 一起进入暂存区，`main` 的 HEAD 保持不变。进入示例输出的目录后，可以先执行 `git diff --cached`。若要完成交付，自行提交并执行 `gws apply --continue JOB`，将 JOB 替换为 `gws ls` 中的任务 ID。

## 选择命令

| 想做什么 | 命令 |
|---|---|
| 创建或进入工作空间 | `new`、`use`、`path` |
| 查看基线、修改和目标状态 | `ls`、`show`、`status` |
| 检查差异和提交 | `diff`、`log`、`commit` |
| 预演、交付或继续任务 | `apply`、`finish` |
| 移除空间和检查遗留资源 | `rm`、`doctor`、`gc` |
| 检查自动化能力 | `capabilities --json` |

用 `gws help apply` 查看应用策略和任务恢复参数。下方的开发场景彼此独立。

## 当前在 a，有未提交修改，还要修 b

以下示例假设本地分支 a、b 已有提交。开发空间只继承指定提交，原检出里的暂存、未暂存和本地文件留在原处。

```sh
gws new fix-b --base b --no-enter
gws new feature-a --no-enter
gws ls
gws path fix-b
gws path feature-a
```

在各自路径开发并测试。未加载 Shell 集成时，可用 `gws use fix-b` 打开子 Shell，完成后 `exit`。在对应空间审核文件并提交。

```sh
gws diff --stat
git status --short
git add -p
gws commit -m "完成当前任务"
```

默认只提交暂存区。提交说明以 `--` 开头时，写成 `gws commit -m=--text`，避免把选项当作提交说明。新增文件需要显式 `git add`，也可以审核后用 `gws commit -a -m "说明"` 暂存并提交全部修改。使用 IDE 或普通 Git 产生的提交需要审核范围，见下文。

回到原目录分别交付。

```sh
gws apply fix-b --dry-run
gws apply fix-b
gws apply feature-a
```

b 未检出时可直接快进。若 a 有本地跟踪文件修改，返回 `target_dirty` 和任务 ID，目标不变。用户处理完原有工作后运行 `gws apply --continue <job-id>`。若 a 正常前进，将基于新提交重新集成。单空间也可以用 `gws finish feature-a` 完成交付与清理。仅 `apply` 不删除开发空间。

## 三个空间从完全相同的代码开始

```sh
BASE=$(git rev-parse --verify 'refs/heads/a^{commit}') &&
  gws new api --base "$BASE" --no-enter &&
  gws new docs --base "$BASE" --no-enter &&
  gws new tests --base "$BASE" --no-enter
```

源空间必须已提交且干净。按命令行顺序集成，为整批选择一种交付方式。

| 命令 | 结果 |
|---|---|
| `gws apply api docs tests --into a` | 尽可能复用原提交，分叉时重放，无新增合并提交。重放会改变提交 ID |
| `gws apply api docs tests --into a --stage` | 一次写入 a 的文件及索引，HEAD 不动，应用不创建提交。a 必须已有独立可写检出 |
| `gws apply api --into a --ff-only` | 只复用已有单链，分叉即拒绝 |

目标分支名称须与 `git branch --list` 中的大小写完全一致。存在仅大小写不同的同名分支时会拒绝交付。SHA 和托管分支作为基线时没有默认目标，须指定 `--into`。从开发空间创建子任务时只交付子任务自己的提交，若依赖父任务，先将父任务一起纳入计划。

### 暂存与恢复

- `staged` 后，在目标检出执行 `git diff --cached`，审核后自行提交。用 `gws apply --verify <job-id>` 只读核对，`gws apply --continue <job-id>` 确认交付。自动确认要求存在以原目标为唯一父提交、树与候选完全相同的可达提交。
- 同一目标的重叠批次返回 `delivery_overlap`，先核对原任务。拆分提交或混入其他修改时，`--abort` 只关闭暂存跟踪，保留用户修改和未确认记录。
- `merge_conflict` 后，在返回的 `integration_path` 解决冲突并暂存，执行 `gws apply --continue <job-id>`。如果仍在集成目录里完成交付，gws 会保留当前目录。离开后执行 `gws gc` 清理。需要放弃时使用 `gws apply --abort <job-id>`。检测到人工修改会拒绝删除。若目标已前进、需要保留解决结果并重新规划，可执行 `gws apply --abort <job-id> --keep-integration`。它会关闭未发布任务并保留集成目录和保护引用，`gws doctor` 会列出路径，`gc` 会跳过它。新任务不会自动导入这些修改。
- `gws rm <id>` 检查交付记录和本地文件。批次确认后逐个清理。`--force` 会丢弃指定源的修改和未交付提交，仍受所有权与活动任务保护。
- Git 拒绝更新且目标仍与写入前一致时，任务进入 `pending`。处理报错中的原因后，可执行 `gws apply --continue <job-id>` 重试或 `gws apply --abort <job-id>` 中止。
- `recovery_required` 时，先用 `gws doctor` 查看任务和路径，再用 `gws apply --continue <job-id>` 核验。已完成的写入只补记结果。若核实目标仍为写入前状态，本次仅转回 `pending`，再次继续才会尝试写入。结果不明时保留现场，受影响分支暂停交付。
- 遇到损坏或缺失的记录时，`doctor` 仍会展示可读记录和异常路径。先备份现场，再核对元数据。不要手动删除不明记录。用 `gws gc --dry-run` 查看清理候选，`gws gc` 会重新核验目录和文件，只清理可确认安全的资源。

### 自动化

[JSON v4 接口说明](docs/json.zh.md)列出版本、路径、文件差异和提交记录的结构。使用 `gws diff --json` 读取文件列表，使用 `gws log --json` 读取提交数组。

非交互调用加 `--json`，检查退出码以及 `data.state` 或 `error.code`。仅 `applied` 和 `already_applied` 表示已确认交付。接口仍在开发。

```sh
gws capabilities --json
gws apply api --into a --dry-run --json
```

若预演返回 `review_required`，人工审核提交清单、目标和顺序后，将完整 `plan_digest` 通过 `--accept-plan` 传给同一预演和正式申请。目标变化导致 `plan_changed` 时，核对新计划，再使用 `gws apply --continue <job-id> --accept-plan <新摘要>`。不要自动批准摘要。

## 遇到错误时

终端中的 `Error` 说明命令为什么停止，`Next` 给出下一步操作。提示中的 `FILE`、`ID`、`REF` 分别替换为实际文件路径、工作空间 ID 和 Git 引用。命令只作提示，gws 不会替你创建初始提交或更改 Git 配置。

| 现象 | 如何处理 |
|---|---|
| `gws new` 提示当前分支没有提交 | 若已有可用分支，执行 `git branch --all` 后用 `gws new --base REF` 指定基线。新仓库先审核要纳入的文件并创建首个提交。工作空间名称可以省略 |
| 工作空间找不到或名称重复 | 用 `gws ls -v` 查看第一列的完整 ID。工作目录移动后，用 `git worktree list` 核对实际路径 |
| 目标有本地修改或集成发生冲突 | 核对提示中的目标或集成目录，处理后按输出的任务 ID 继续。用 `gws doctor` 查找已有任务 |
| 交付成功但清理失败 | 用 `gws status ID` 检查源空间，保留本地文件，避免重复交付 |

脚本使用 `--json` 时，按退出码和 `error.code` 判断结果，可向用户展示 `error.message` 与 `error.details.hint`。提示文本仅供阅读。

## Go SDK

其他 Go 项目可以导入 `github.com/sanm00/gitworkspace/sdk`，直接管理工作空间、提交和批量交付。运行时需要 Git，无需安装 gws。在调用方模块中执行 `go get github.com/sanm00/gitworkspace/sdk@v1.4.0`，详见[接入指南](https://github.com/sanm00/gitworkspace/blob/v1.4.0/docs/sdk.md)。

## 开发模式

需要 Go 1.25+、Git 和 Make。手动提交需要本地 Git 用户身份。端到端测试自行配置临时身份，需要 Python 3 和支持 `rebase --update-refs` 的 Git。竞态检测还需要 C 编译器。

### 直接运行源码

在项目根目录执行 `go run`，无需安装。修改代码后重新执行命令即可运行最新源码。

```sh
go run ./cmd/gws --help
go run ./cmd/gws apply --help
go run ./cmd/gws --version
go run ./cmd/gws capabilities --json
go run ./cmd/gws ls
```

`gws` 根据当前目录识别要操作的 Git 仓库。在项目根目录执行最后一条命令，列出的是本项目的工作空间。

用 `gws --help` 按工作流程浏览全部命令。查看某条命令的参数和示例时，`gws help apply`、`gws apply --help` 和 `gws apply -h` 等效。在 Git 仓库外也可以查看帮助。

### 在其他仓库调试

在项目根目录构建开发版，并将 `bin/` 临时放到当前终端的 `PATH` 最前面。用 `command -v gws` 确认实际运行的是本项目的 `bin/gws`。

```sh
GWS_ROOT="$PWD"
make build
export PATH="$GWS_ROOT/bin:$PATH"
command -v gws
gws --version
```

创建工作空间需要基线分支已有提交。可以进入已有的测试仓库，也可以在同一终端新建一个临时仓库，准备好后续示例使用的 a、b 分支。

```sh
DEMO=$(mktemp -d) &&
  git init -b a "$DEMO" &&
  cd "$DEMO" &&
  git commit --allow-empty -m "初始提交" &&
  git branch b &&
  gws new demo --no-enter &&
  gws ls
```

修改源码后，在测试仓库中执行 `make -C "$GWS_ROOT" build` 即可更新开发版。构建后当前目录仍是测试仓库，可直接重新运行 `gws` 命令。

### 运行测试

在项目根目录执行以下命令。如果刚运行了临时仓库示例，先用 `cd "$GWS_ROOT"` 返回。

```sh
make help     # 列出所有构建目标
make test     # 构建、Go 单元测试和 CLI 端到端测试
make lint     # gofmt 格式检查和 go vet
make race     # Go 竞态检测
make check    # 运行以上全部检查
```

[CLI 端到端测试](tests/workflow.py)自行创建和销毁临时仓库。场景与设计编号见[测试索引](docs/testing.md)。单独复测某个场景可在构建后执行 `python3 tests/workflow.py Workflow.test_dirty_batch_replan_and_confirm`。

## 当前边界

- 使用 Git 公共目录下的 `gws/` 和 `refs/gws/`。本版不自动迁移旧状态。请在新仓库或独立克隆中试用，避免与旧客户端混写。
- 暂不提供快照、自动同步、自动运行项目测试和远程发布。浅克隆、稀疏检出、子模块、非标准过滤器等场景不属于已验证范围。逐文件校验会保守拒绝部分换行转换或过滤器。
- Git hooks 可能有外部副作用，预演也会创建临时检出。锁只协调本工具。分支引用、工作树文件和索引无法组成跨进程事务。外部写入、进程退出及磁盘故障的全部恢复路径尚未验收。
- `doctor` 和 `gc --dry-run` 目前提供基础诊断。清理范围限于可核实的资源。未确认批次会保留核对证据。设计中的完整 JSON 契约及全部验收用例仍在完善。

## 参与项目

- [贡献指南](CONTRIBUTING.md) · [行为准则](CODE_OF_CONDUCT.md) · [安全问题私下报告](SECURITY.md)
- [设计与验收矩阵](docs/design.zh.md) · [发布流程](docs/releasing.md) · [更新日志](CHANGELOG.md)

本项目采用 [MIT 许可证](LICENSE)。
