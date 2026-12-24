# gws JSON v4

## 调用

```sh
gws capabilities --json
gws --version --json
gws path issue-101 --json
gws diff issue-101 --stat --json
gws log issue-101 -n 5 --stat --json
```

每次调用从标准输出读取一个 JSON 对象。检查退出码和顶层 `error` 后再使用 `data`。错误时退出码为 1，`data` 为 null，按 `error.code` 分派，`error.details` 可选。不要用人类可读的提示文字判断状态。

例如在工作空间内执行 `gws diff --staged --uncommitted --json` 会返回参数错误。可用下列命令快速检查协议版本和所需能力。

```sh
gws capabilities --json | jq -e '
  .schema_version == 4 and .error == null and
  (.data | .version_json and .structured_path and .structured_diff and .structured_log)
'
```

## v4 返回字段

### 安装 Skill

先检查 `gws capabilities --json` 返回的 `data.skill_install` 是否为 `true`。早期 v4 客户端没有此字段。执行 `gws skill install DIR --json` 或 `gws skill install --dir DIR --json`，无需打开仓库。

- `command` 为 `skill`，`data.name` 为 `git-workspace`，`data.path` 是安装后的 SKILL.md 绝对路径。
- `data.state` 为 `installed`（首次安装）、`unchanged`（相同内容）或 `updated`（显式覆盖）。
- 目录参数无效返回 `invalid_argument`。内容冲突返回 `skill_exists`，确认可以替换后加 `--force`。无法写入、子目录或目标文件为符号链接时返回 `skill_install_failed`。失败退出码为 1。

### 工作空间查询和版本

| 调用 | data 中的字段 |
| --- | --- |
| `--version --json` | `version` 为构建版本，顶层 `command` 为 `version` |
| `path --json` | `id` 为工作空间 ID，`worktree_path` 为已校验的目录 |
| `diff --json` | `id`、`base`、`head`、`scope`、`files[]`，使用 `--stat` 时另有 `stats[]` |
| `log --json` | `id`、`base`、`head`、`commits[]`。每条提交包含 `id`、`author_name`、`author_email`、`authored_at`、`subject`。使用 `--stat` 时每条提交另有 `stats[]` |

`base` 是本次任务的起点，`head` 是读取时的提交。日志范围为 `base..head`，可用 `-n` 限制条数。提交 ID 使用完整哈希，作者时间使用带时区的 ISO 8601。没有记录时返回空数组。

### 文件差异

- 默认 `scope=base`，比较任务起点和工作区。
- `--staged` 对应 `scope=staged`，比较 HEAD 和暂存区。
- `--uncommitted` 对应 `scope=uncommitted`，比较暂存区和工作区。
- `files[]` 记录相对路径 `path` 和单字符 Git 状态 `status`。例如 A、M、D、R 分别表示新增、修改、删除、重命名。重命名和复制还提供 `old_path`。除暂存模式外，包含未跟踪且未被忽略的文件，标记为 `?`。
- `stats[]` 采用 Git numstat 语义，包含 `path`、可选的 `old_path` 及行数 `added`、`deleted`。二进制文件的行数为 null。未跟踪文件没有行数统计。请按路径关联，勿按数组下标匹配。
- 文件路径必须是 UTF-8，遇到无法表示的路径时返回 `invalid_path_encoding`。读取文件列表、行数和未跟踪项涉及多次 Git 调用。需要一致快照时先暂停并发写入。
