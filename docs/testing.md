# 测试索引

[设计验收矩阵](design.zh.md#19-测试矩阵与验收标准)描述目标行为。下表列出 [CLI 测试](../tests/workflow.py)中可复现的代表场景，方法名省略 `Workflow.test_` 前缀。一个编号可能包含多种条件，表中列出测试方法不代表所有故障时点都已验证。

在仓库根目录运行完整检查或单个场景。端到端测试只操作临时仓库。

```sh
make check
make build
python3 tests/workflow.py Workflow.test_pending_cannot_bypass_uncertain_delivery
```

| 编号 | 场景 | 测试方法 |
| --- | --- | --- |
| T01、T03 | 原目录有修改、跨基线排除父提交 | `cross_branch_pending_finish`、`cross_base_excludes_parent_and_respects_rebase` |
| T02、T11 | 同名空间、竞争发布、未决任务 | `concurrent_same_name`、`concurrent_publication`、`pending_cannot_bypass_uncertain_delivery` |
| T04、T34 | rebase 直接和间接占用 | `cross_base_excludes_parent_and_respects_rebase`、`rebase_reserves_b` |
| T05、T06 | 冲突继续、快进策略与合并配置 | `linear_conflict_abort_and_continue`、`linear_batch_incremental`、`cross_base_excludes_parent_and_respects_rebase` |
| T07、T25、T26 | 本地文件冲突与隐藏修改 | `protection`、`hidden_changes_and_history_override`、`gc_rejected_hook` |
| T08 | 增量、撤销和同名分支重建 | `linear_batch_incremental`、`post_merge_failure_and_reused_branch_name` |
| T09、T32 | 暂存确认、拆分提交与中止 | `frozen_stage_overlap_verify`、`split_stage_does_not_authorize_cleanup` |
| T10 | 预演、策略拒绝和钩子失败 | `reviewed_preview_does_not_authorize_write`、`rejected_publication_can_retry_or_abort`、`gc_rejected_hook` |
| T12 | 状态损坏、创建和清理中断、发布前后恢复 | `doctor_reads_damaged_records_without_repairing`、`interrupted_workspace_lifecycle`、`interrupted_before_write`、`publication_recovery` |
| T13、T17 | 二进制、特殊路径、可执行位、链接和空白 | `stage_special_paths_and_whitespace` |
| T14 | 同步重放、恢复引用、冲突继续与中止、忽略路径保护 | `sync_replay_and_recovery`、`sync_conflict_isolation`、`sync_ignored_collision`、`sync_rejected_ref_update` |
| T14 | 同步写入前检查、钩子拒绝后的重试、残留目录清理 | `sync_ignore_change`、`sync_preserves_current_directory`、`sync_retry_after_commit_hook`、`gc_sync_residue`、`gc_preserves_active_and_kept_sync` |
| T15、T24 | 手动快进、未知提交、共享提交去重 | `unknown_history_and_shared_commits`、`empty_and_duplicate_changes` |
| T16 | 符号引用、悬空引用、大小写别名 | `protection`、`busy_source_and_dangling_target`、`exact_branch_identity` |
| T18、T22 | 检出身份变化、发布钩子与结果核验 | `switch_before_publication_needs_new_plan`、`post_merge_switch_freezes_both_branches`、`post_merge_failure_and_reused_branch_name` |
| T19、T20 | 原始空提交、意外变空与净变化抵消 | `empty_and_duplicate_changes`、`no_changes_and_cancelled_batch` |
| T23、T30、T31 | 旧摘要失效、预演冲突和再次前进 | `reviewed_preview_does_not_authorize_write`、`unknown_history_and_shared_commits`、`external_commit_review` |
| T27、T28 | 未结束合并、替换引用和 grafts | `busy_source_and_dangling_target`、`hidden_changes_and_history_override` |
| T29 | 首步冲突和暂存后续提交 | `first_step_conflict_then_stage`、`stage_conflict_continue` |
| T33 | 交互式同意和拒绝、非交互式复核 | `interactive_review`、`external_commit_review` |
| T35 | 重叠批次与并发请求 | `frozen_stage_overlap_verify`、`concurrent_publication` |
| T36 | 嵌套空间的基线与交付范围 | `nested_workspace_and_target` |
| T37、T38 | 固定基线和目标前进后的零提交暂存 | `frozen_stage_overlap_verify`、`dirty_batch_replan_and_confirm` |

日常操作回归包括 `daily_shortcuts`、`shell_navigation`、`finish_remembers_other_target`、`finish_inside_and_ignored_files`、`interactive_finish`、`resume_ambiguity`、`shortcuts_are_scoped_to_checkout`。

额外回归包括 `manual_integration_can_be_preserved`、`locked_worktree_remains_usable` 和 `commit_missing_message_is_read_only`。帮助、错误提示和 README 示例也会在 `make check` 中运行。

## 验证边界

- T12 的部分中断通过写入中间状态模拟。仍需覆盖真实断电、磁盘写满以及每个持久化步骤之间的进程退出。
- T11、T18、T34、T35 已覆盖部分并发顺序。外部 Git 进程与文件系统写入无法由 gws 锁统一控制。
- T07、T13、T25、T26 还需在不同文件系统上验证更多大小写、权限和路径替换组合。
- T14 的快照、T21 的自定义检查属于后续扩展。
