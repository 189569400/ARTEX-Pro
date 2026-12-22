# 蜜罐任务 Runner 生命周期 fail-closed 复核

## 发现

服务恢复后，已有的蜜罐对抗任务可能遇到 Runner 配置缺失或回退。暂停/继续逻辑对非专用兼容 Runner 缺少生命周期接口时返回成功；停止逻辑也可能把没有释放接口当作已释放。这样会让控制面状态与实际隔离状态脱节。

## 修复

- 蜜罐对抗任务暂停、继续及释放 Runner 前都要求专用 Worker Runner。
- 缺少专用 Runner 时，暂停/继续记录沙箱生命周期错误；停止保留 `stopping` 状态并返回可重试错误。
- 普通兼容任务仍按现有路径处理；专用 Runner 缺少具体暂停、继续或关闭接口时仍会返回错误。

## 验证

- `GOCACHE=/private/tmp/artex-go-cache go test ./server -run 'Test(IsolatedTaskSandboxLifecycleFailsClosedWithoutDedicatedRunner|SandboxPauseRequiresSupervisorForIsolatedTask|TaskRunnerPauseAndResumeUseDedicatedLifecycleController|SandboxLifecycleErrorTracksPauseAndResumeFailures)$' -count=1`：通过。
- `GOCACHE=/private/tmp/artex-go-cache go vet ./server`：通过。
- `gofmt` 与 `git diff --check`：通过。
- 本次未连接靶场，未操作运行中的 ARTEX 或 Runner 容器。

## 限制

这项修复保证控制面不再把缺少 Runner 能力误报为成功。若现有容器仍在运行而控制面没有可用的专用 Runner，系统无法从缺失的控制通道冻结或释放该容器；任务会显示异常或保留可重试停止状态，部署恢复后才能完成处置。线上容器尚未更新，独立留出集和跨批次识别率也仍未验证。
