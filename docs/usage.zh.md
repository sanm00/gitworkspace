# gws 日常开发使用手册

[项目首页](../README.md) · [文档索引](README.md) · [命令速查](#命令速查)

一个需求用一个工作空间。每个空间有独立的文件目录和 Git 暂存区，原仓库里没提交的修改会留在原处。平时照常用 Git 和 IDE，完成后再把选定的提交交付给本地分支。

| 我现在想做什么 | 从这里开始 |
|---|---|
| 第一次使用 | [准备终端](#准备终端) |
| 开发一个需求 | [新建、开发和交付](#新建开发和交付) |
| 在几个需求之间切换 | [并行开发](#并行开发) |
| 手上有未提交的代码，临时要修 Bug | [临时修复其他分支](#临时修复其他分支) |
| 主分支前进了 | [同步本地目标分支](#同步本地目标分支) |
| 多个 AI Agent 分别开发，最后统一审核 | [批量审核和交付](#批量审核和交付) |
| 交付中断或清理失败 | [异常处理](#异常处理) |

## 准备终端

本手册对应当前源码。已发布的 v1.0.0 缺少部分新命令。按[安装说明](../README.md#安装)准备好 Go 和 Git，在 **gws 源码根目录**构建并加入当前终端的搜索路径。

```sh
make build
export PATH="$PWD/bin:$PATH"
gws --version
gws --help
```

根据使用的 Shell 选择一条命令，启用目录切换和 Tab 补全。

| Shell | 在当前终端执行 |
|---|---|
| Zsh | `eval "$(gws init zsh)"` |
| Bash | `eval "$(gws init bash)"` |

希望每次打开终端都生效时，先保证新终端能找到 `gws`，再将对应的初始化命令写入 `~/.zshrc` 或 `~/.bashrc`。Zsh 的初始化命令放在 `compinit` 之后。

接下来进入**要开发的项目**。各场景相互独立，假设原目录检出了已有提交的本地 `main` 分支，且已启用 Shell 集成。第一次试用也可以先跑[临时仓库示例](../README.md#快速体验)。

> **没有启用 Shell 集成时**，交互式 `new` 和 `use` 默认打开子 Shell。开发完成后，先用 `exit` 回到原目录，再执行 `gws finish login`。直接在空间内执行 `finish` 会在交付后保留当前目录，离开后可用 `gws rm login` 清理。

## 新建、开发和交付

### 新建空间

在原目录执行以下命令，基于当前分支最新的本地提交创建并进入 `login`。默认交付目标是 `main`。

```sh
gws new login
gws status
gws open
```

`gws open` 默认调用 `code`。使用其他编辑器时，可把 `GWS_EDITOR` 设置为对应的可执行文件路径，也可以用 `gws path login` 查看目录后自行打开。

**继续已有任务用 `gws use login`。** 每次执行 `gws new login` 都会新建空间。遇到重名时，用 `gws ls -v` 查完整 ID，再用 ID 代替名称。

### 查看并提交修改

写完代码，运行项目自己的测试，再检查提交范围。

```sh
gws status
gws diff --stat
gws diff
git status --short
```

按需选择一种提交方式。

| 想提交的内容 | 操作 |
|---|---|
| 只提交已选中的修改 | 用 `git add -p` 选取修改，新增文件用 `git add -- 文件名`，再执行 `gws commit -m "完成登录功能"` |
| 所有修改，包括未被忽略的新文件 | 确认清单后执行 `gws commit -am "完成登录功能"` |
| 继续使用 Git 或 IDE | 照常暂存和提交，交付时核对提交标题、ID 和目标分支，确认后输入 `y` |

注意 `gws commit -am` 会先执行 `git add -A`。如果目录里有临时文件或本地配置，先确认它们没有被纳入提交。

### 完成交付

在 `login` 空间里检查提交，确认没有遗留的未提交修改后执行以下命令。

```sh
gws log
gws finish
```

看到 `State applied` 和 `Cleanup removed`，表示已完成本地交付并清理空间。通过 Shell 集成进入空间后，无参数的 `gws finish` 会在清理成功后回到进入前的目录。可以运行 `git log -1 --oneline` 检查目标分支，远程推送按团队流程单独完成。

如果从 `login` 临时进入 `hotfix`，在 `hotfix` 里执行 `gws finish` 并清理成功后会回到 `login`。完成 `login` 后再执行一次 `gws finish`，就会回到最初的目录。

### 如何选择交付命令

以下命令都从原目录执行，按需要选择其中一种。

| 命令 | 目标分支会发生什么 | 源空间 |
|---|---|---|
| `gws apply login -n` | 预演，不写入目标 | 保留 |
| `gws apply login` | 尽量复用原提交，分叉时重放 | 保留，方便继续开发 |
| `gws apply login -s` | 写入文件和暂存区，HEAD 不动，等待人工提交 | 保留 |
| `gws finish login` | 交付单个空间，已确认交付时只做清理 | 安全检查通过后移除 |
| `gws rm login` | 只清理空间，目标保持原样 | 有未交付提交或本地文件时会拒绝 |

如果之前执行过 `gws apply login -t release`，只想清理就用 `gws rm login`。再次使用 `finish` 时需要明确指定目标，避免把同一份改动又交付到 `main`。

## 并行开发

在原目录创建三个任务。`new -n` 会留在原目录，方便连续创建。

```sh
gws new login -n
gws new payment -n
gws new order -n
gws ls
```

示例输出如下。星号标记当前所在空间，`COMMITS` 是从任务起点开始的提交数，`CHANGES` 是 Git 状态中的变动条目数，`JOBS` 显示活动交付任务。

```text
BASE  TARGET  COMMITS  CHANGES  JOBS    NAME
main  main    0        3        -     * login
main  main    0        0        -       order
main  main    2        0        -       payment
```

在各自的终端里从原目录执行 `gws use login` 或 `gws use payment`。也可以在原目录直接用 `gws open order` 打开另一个项目窗口。查看其他空间时无需切换目录。

```sh
gws status payment
gws diff payment --stat
gws log payment
```

每个任务独立完成时，在原目录执行 `gws finish payment`。如果几个任务需要一起交付，等它们都提交且工作区干净后，执行 `gws apply login payment order`。工具按命令行顺序集成，依赖项放在前面。整批交付确认后，用 `gws rm` 逐个清理。

## 临时修复其他分支

你正在 `login` 空间开发，代码改到一半，临时需要修复本地 `release` 分支。直接从 `login` 空间执行以下命令。

```sh
gws new hotfix -b release
gws status
```

检查 `Target` 为 `release`。原来 `login` 的暂存区和文件保持原样，无需先执行 `git stash`。修复并测试后，在 `hotfix` 空间执行以下命令。

```sh
gws diff --stat
gws commit -am "修复线上登录异常"
gws finish
```

清理成功后会返回刚才的 `login` 目录。用 `gws status` 核对之前的改动。若目标检出有本地修改，先按[异常处理](#异常处理)保存目标上的工作。

## 同步本地目标分支

假设 `login` 开发了几天，`main` 已经前进。先提交空间内的修改，并处理完该空间的活动交付任务。在原目录确认当前分支为 `main`。如果已有上游且需要远程更新，可先运行 `git pull --ff-only`。

```sh
gws sync login
gws log login
gws diff login --stat
```

在 `login` 空间内可以直接运行 `gws sync`。同步使用最新的**本地**目标，不主动拉取远程代码。目标必须仍包含原基线。同步把未交付的提交重放到新起点，只更新开发空间。

```text
同步前                     同步后
main   A──B──C             main   A──B──C
        ╲                                ╲
login    D──E              login          D′──E′
```

重放可能改变提交 ID。同步后 `gws log` 和 `gws diff` 从新起点计算，`gws show login` 可查看初始基线。

**同步冲突**时，在提示的独立目录里解决冲突，用 `git add` 暂存已解决的文件，再回到原目录执行 `gws sync login --continue`。开始写入前可用 `gws sync login --abort` 中止。需要保留手工处理的文件时，追加 `--keep-integration`。写入已经开始时，保留索引和文件，按提示用 `--continue` 核验并完成。

| 同步时遇到的情况 | 处理方式 |
| --- | --- |
| 当前子目录可能被删除 | 回到空间根目录，执行 `gws sync --continue` |
| 新的忽略规则会让本地文件变成未跟踪文件 | 将提示的文件移到空间外妥善保存，再执行 `gws sync login --continue`。也可以用 `--abort` 取消 |
| 提交钩子拒绝重放 | 修复钩子后执行 `gws sync login --continue`。如果钩子改写了文件，先保存修改，必要时用 `gws sync login --abort --keep-integration` 保留现场 |
| 已显示 `synced`，但临时目录清理失败 | 用 `gws doctor` 找到目录，检查锁和本地修改。离开该目录后，用 `gws gc --dry-run` 预览，再用 `gws gc` 清理 |

## 批量审核和交付

假设三个 AI Agent 分别负责接口、前端和测试。你希望它们从完全相同的代码开始，最后在 `main` 审核整批修改并自行提交。

### 固定起点，分配目录

在检出 `main` 的原目录固定一次提交 ID。即使创建过程中 `main` 前进，三个空间也使用同一个起点。

```sh
base=$(git rev-parse --verify HEAD)
gws new api -b "$base" -n
gws new frontend -b "$base" -n
gws new tests -b "$base" -n
```

把 `gws path api`、`gws path frontend`、`gws path tests` 输出的实际路径分别交给对应的 Agent。让每个 Agent 在自己的目录开发、测试、提交，最后由你统一交付。使用提交 ID 创建的空间没有默认目标，交付时需要 `-t main`。

### 预演并暂存

在原目录核对每个空间的修改。确保三个空间都已提交、没有未提交的代码，且 `main` 的工作区和索引干净。

```sh
gws ls
gws diff api --stat
gws diff frontend --stat
gws diff tests --stat
gws apply api frontend tests -t main -s -n
```

这里的 `-s` 表示暂存，`apply -n` 表示预演。若看到 `review_required`，预演只完成了提交范围检查。先核对每条提交及目标，再按提示用审核摘要进行完整预演。预演的批准不会自动授权正式写入。

确认后执行以下命令。

```sh
gws apply api frontend tests -t main -s
git diff --cached --stat
git diff --cached
```

看到 `State staged` 后，改动已进入 `main` 的暂存区，HEAD 保持不变。运行项目测试，确认结果后，把整批修改合成一个提交。避免混入无关修改或拆成多个提交，否则工具无法自动确认这批交付。

```sh
git commit -m "完成用户模块开发"
gws verify
gws continue
```

`verify` 只核对结果。匹配成功后，`continue` 登记交付。确认状态为 `applied` 后再分别清理。

```sh
gws rm api
gws rm frontend
gws rm tests
```

## 异常处理

先看终端中的 `Error` 和 `Next`。不确定上一次操作停在哪里时，执行 `gws status login` 或 `gws doctor`。

| 遇到的情况 | 下一步 |
|---|---|
| 目标分支有本地修改 | 到提示的目标目录保存原来的修改，确认状态干净后执行 `gws continue login` |
| 交付发生冲突 | 在提示的集成目录解决冲突并暂存，回原目录执行 `gws continue login` |
| 想放弃交付 | 先核对任务，再执行 `gws abort login`。已暂存的批次只会停止跟踪，目标文件和暂存内容会保留 |
| 暂存后无法确认 | 执行 `gws verify login`，检查是否拆分了提交或混入了其他文件 |
| 交付成功但清理失败 | 用 `gws status login` 和空间内的 `git status --ignored` 找到需保留的文件，妥善保存后执行 `gws rm login` |
| 提示有多个候选任务 | 用 `gws ls -v` 或 `gws doctor` 核对，再用 `gws apply --continue JOB`、`--verify JOB` 或 `--abort JOB` 指定实际任务 ID |
| 需要检查临时目录 | 先用 `gws gc --dry-run` 查看候选，确认后用 `gws gc` 清理可验证的临时资源 |

不指定空间名时，`gws continue`、`gws verify` 和 `gws abort` 只在主检出中查找仓库内唯一匹配的交付任务。在开发空间内只匹配该空间，在交付集成目录内只匹配对应任务。用空间名选择批量任务时，操作影响**整个批次**。同步冲突要回到开发空间执行 `gws sync --continue` 或 `gws sync --abort`。

## 命令速查

| 操作 | 命令 |
|---|---|
| 新建并进入 | `gws new login` |
| 进入已有空间 | `gws use login` |
| 查看所有空间 | `gws ls`，已有空间时也可直接输入 `gws` |
| 查看当前空间 | `gws status` |
| 查看修改和提交 | `gws diff`、`gws log` |
| 同步本地目标 | `gws sync` |
| 提交已暂存的修改 | `gws commit -m "完成登录功能"` |
| 交付并保留空间 | `gws apply` |
| 交付并清理空间 | `gws finish` |
| 查看具体参数 | `gws help apply`，其他命令同理 |

[返回项目首页](../README.md) · [查看当前边界](../README.md#当前边界)
