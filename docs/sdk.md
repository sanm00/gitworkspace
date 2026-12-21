# Go SDK 接入指南

在 macOS 或 Linux 上使用 Go 1.25+，确保 PATH 中有 Git（建议 2.38+）。SDK 在进程内调用工作空间管理逻辑，无需安装 gws。Git 仍会读取本地配置并可能执行钩子，请只操作可信仓库。提交前配置好 Git 用户名和邮箱。

## 在另一个 Go 模块中试用

v1.0.0 不含 SDK。在调用方的 Go 模块目录中将下面的路径换成包含 `sdk/` 的源码根目录。`replace` 仅用于本地开发。

```sh
go mod edit -replace github.com/sanm00/gitworkspace=/path/to/gitworkspace
go get github.com/sanm00/gitworkspace/sdk
```

将下面代码保存为 `main.go`，运行 `go run . /path/to/repo`。选择一个已有提交且检出本地分支的测试仓库。示例创建独立工作空间并打印路径，保留工作空间供后续编辑。

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"

    "github.com/sanm00/gitworkspace/sdk"
)

func main() {
    if len(os.Args) != 2 {
        log.Fatal("usage: demo REPO")
    }
    client, err := sdk.Open(os.Args[1])
    if err != nil {
        log.Fatal(err)
    }
    ctx := context.Background()
    ws, err := client.Create(ctx, sdk.CreateOptions{Name: "feature-login"})
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(ws.ID, ws.Path)
}
```

在 `ws.Path` 中完成修改后，用同一个客户端提交并预演。示例中的 `All` 会暂存该工作空间里的全部修改，包括未被忽略的新文件。只提交已暂存内容时省略它。

```go
head, err := client.Commit(ctx, ws.ID, sdk.CommitOptions{
    Message: "Implement login", All: true,
})
if err != nil {
    log.Fatal(err)
}
opts := sdk.ApplyOptions{IDs: []string{ws.ID}, DryRun: true}
plan, err := client.Apply(ctx, opts)
if err != nil {
    log.Fatal(err)
}
fmt.Println(head, plan.State, plan.CanApply, plan.PlanDigest, plan.Commits)
```

## 交付与恢复

- 工作空间允许重名，优先保存并使用 `ws.ID`。用 `List`、`Get` 查询记录，访问目录前用 `Path` 核验工作树。检查 `Status.Error` 和 `Status.TargetError` 后再使用状态字段。
- `Apply` 按 IDs 顺序交付，支持 `sdk.Linear`（默认）、`sdk.FastForwardOnly` 和 `sdk.Stage`。设置 `Into` 指定本地目标分支。预演不会更新目标。审核来源、目标和提交后，将 `DryRun` 设为 false，按需把已审核的摘要填入 `AcceptPlan` 并重新调用。收到 `plan_changed` 时重新审核。
- 即使 err 为 nil，也应检查 `Result.State`。保留 `JobID`。处于 `staged` 时在目标分支创建单个提交，用 `Verify(ctx, jobID)` 检查，确认 `Verification == "exact"` 后用 `Continue(ctx, jobID, sdk.ContinueOptions{})` 完成记录。
- 用 `var e *sdk.Error` 和 `errors.As(err, &e)` 读取 `e.Code` 和 `e.Details`。`merge_conflict` 时在 `Result.IntegrationPath` 解决冲突并暂存，然后继续任务，或用 `Abort(ctx, jobID, sdk.AbortOptions{})` 中止。中止暂存任务不会撤销目标暂存区。发布结果不确定时先调用 `Doctor`，核对目标历史，避免盲目重试。
- `Finish` 交付单个工作空间并在确认后清理。也可以单独调用 `Remove(ctx, ws.ID, sdk.RemoveOptions{})`。强制删除可能丢失未提交和未交付的工作。使用 `GC(ctx, true)` 预览可清理的集成工作树。

## 生命周期

客户端固定使用打开时解析的绝对目录，无需 Close。调用间不持有仓库锁，不切换进程工作目录。多个客户端和 CLI 共享仓库状态。Context 可在操作开始前或等待初始锁时取消，不能中断已经开始的 Git 写入。只读诊断不加锁，可能观察到正在进行的操作。

在项目根目录运行 `go doc -all ./sdk` 查看接口，或参考[完整调用测试](../sdk/client_test.go)。
