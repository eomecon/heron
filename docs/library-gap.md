# heron 与 CLI 的职责边界：Options 缺口分析

**日期**: 2026-12-10  
**状态**: 决策文档，指导 v0.0.1 发布

## 背景

`cmd/heron/main.go` 的 `buildAgent` 函数配置了 13 个 agent 参数，但 `heron.Options` 只暴露了 5 个（Gateway、Token、Model、Client、MaxSteps、OnEvent）。这个缺口在 1c-2 切片（把 main.go 改成薄壳）时暴露：如果强行把 CLI 改成调 `heron.Run`，要么丢失功能，要么把 CLI 的界面策略塞进库 API。

本文档分析这 10 个缺失字段，给出分类和结论，明确 v0.0.1 的 API 边界。

## 缺失字段清单

从 `cmd/heron/main.go:159-191` 的 `buildAgent` 提取：

| 字段 | CLI 用法 | heron.Options 现状 |
|------|---------|-------------------|
| SystemTemplate | 从 config 读，回退到 `prompt.DefaultSystem` | ❌ 缺失（Run 硬编码 `prompt.DefaultSystem`） |
| InstanceTemplate | 从 config 读，回退到 `prompt.DefaultInstance` | ❌ 缺失 |
| FormatErrorTemplate | 从 config 读，回退到 `prompt.FormatErrorTemplate` | ❌ 缺失 |
| CostLimit | 从 config 读 | ❌ 缺失 |
| WallTimeLimit | 从 config 读 | ❌ 缺失 |
| MaxConsecutiveFmtErr | 从 config 读，回退到 3 | ❌ 缺失（Run 硬编码 3） |
| OutputPath | 从 config 读 | ❌ 缺失 |
| Mode | `confirm` / `human` / `yolo` | **已加入 v0.0.2 计划**（yolo / confirm 两档，human 留 CLI） |
| WhitelistActions | 从 config 读 | ❌ 缺失 |
| ConfirmExit | 从 config 读 | ❌ 缺失 |
| ActionProtocol | `toolcall` / `text` / `responses` | ❌ 缺失（Run 硬编码 `toolcall`） |
| ActionPattern | 从 config 读（text 协议的正则） | ❌ 缺失 |
| Environment.Env | 从 config 读，传给 `env.NewLocal` | ❌ 缺失（Run 传 `nil`） |

注：`StepLimit` 已在 Options 里叫 `MaxSteps`；`Environment.Cwd` 通过 `Task.Workdir` 传递；`Environment.Timeout` 在 Run 里硬编码 30s。

## 分类与结论

### 库应该有（xylem 接进来就会用到）

**Limits: MaxSteps, MaxCost, WallTime**

- **MaxSteps** 已在 Options 里（叫 `MaxSteps`）。
- **MaxCost** 和 **WallTime** 缺失。xylem 跑生产任务必须有成本和时间上限，否则一个失控的 agent 能烧掉几百美元或跑几天。
- **结论**: v0.0.1 后第一次真实接入时加。加的时候是 MINOR（向后兼容，新字段有零值默认）。

**Mode (yolo / confirm)**

- 审批模式：动作执行前是否需要外部确认。这是 **库的能力**：xylem 生产环境要让审批人（工单、IM、人肉）在动作执行前介入，"加个字段" 表达不了这件事——Mode 提升成库的一等能力，由 `Options.Confirm` 回调承载确认逻辑。
- **语义**: `ModeYolo`（默认，含空值）直接执行；`ModeConfirm` 每个动作执行前调用 `Options.Confirm(ctx, Action)`，被拒绝则中止任务并返回带动作内容的错误。
- **fail-fast**: `ModeConfirm` 而 `Confirm == nil` 时，`Run` 在发起任何模型请求之前返回错误，不许静默退化成 yolo。
- **结论**: 已加入 v0.0.2 计划。`human` 档（人直接输命令）不进库，那是 CLI 的交互形态；`ConfirmExit` 仍留 CLI。

**Whitelist []string**

- 安全边界：限制 agent 能调用的命令白名单。xylem 在生产环境必须能锁死 agent 的行为范围。
- **结论**: 同上，等第一次接入痛点出现再加。

**SystemTemplate string**

- 定制系统提示词。xylem 的第一个任务就需要不同的 system prompt（比如"你是代码审查助手"而不是默认的 SWE-bench agent）。
- **结论**: 同上。

### 可选、暂不加

**ActionPattern**

- text 协议的正则匹配。当前只有 toolcall 协议在生产用，text 和 responses 是实验性的。
- **理由**: 等真有第二个消费者（比如另一个团队要用 text 协议）再加。过早抽象会猜错 API。

**InstanceTemplate, FormatErrorTemplate**

- 提示词模板的细粒度定制。当前 `prompt.Default*` 够用，xylem 的第一个任务不需要改 instance 或 format-error 模板。
- **理由**: 同上。等痛点出现。

**MaxConsecutiveFmtErr**

- 连续格式错误的容忍度。硬编码 3 在大多数场景够用。
- **理由**: 同上。

### 明确留在 CLI

**Mode 的 human 档 (人直接输命令)**

- 交互模式：由人工直接输入命令、不经过模型。这是 **CLI 的界面策略**，不是库的能力。
- **理由**: 库只管"跑一个任务"，不管"人在终端里敲什么"。xylem 调库时永远是 yolo 或 confirm（非交互/审批回调），human 是 CLI 独有的交互形态。
- **实现**: CLI 保留自己的 human 分支，不接入库的 Mode（库的 Mode 只支持 yolo / confirm）。

**OutputPath**

- 轨迹文件写入路径。这是 **CLI 的界面**（用户想保存运行记录），不是库的能力。
- **理由**: 库返回 `Result`，调用方自己决定要不要写文件。xylem 可能把 Result 存数据库而不是文件。
- **实现**: CLI 在 Run 返回后自己写轨迹文件。

**ConfirmExit**

- 任务完成后问用户"要不要继续"。这是 **CLI 的交互循环**，不是库的能力。
- **理由**: 库的 `Run` 跑完一个任务就返回，不管"要不要再跑一个"。CLI 自己实现这个循环。

**Environment.Env (map[string]string)**

- 传给 agent 的环境变量。这是 **CLI 的策略**（从 config 读、从父进程继承、还是硬编码）。
- **理由**: 库的 `env.NewLocal` 接受 env map，但"这个 map 从哪来"是调用方的事。xylem 可能从自己的 config 读，而不是从 YAML 文件。
- **实现**: 如果 xylem 需要传环境变量，应该在调 Run 前自己构建 env map，然后通过某种方式传给 Run。但当前 Run 不接受 env map，所以 xylem 的第一个任务可能不需要环境变量，或者需要时再加（那时是 MINOR）。

**ActionProtocol (toolcall / text / responses)**

- 动作解析协议。当前只有 toolcall 在生产用。
- **理由**: 等真有第二个协议在生产用再加。过早抽象会猜错 API。

## v0.0.1 决策

**v0.0.1 就用现在这套 API 打 tag**：

```go
type Options struct {
    Gateway string
    Token   string
    Model   string
    Client  Client
    MaxSteps int
    OnEvent func(Event)
}

type Task struct {
    Instruction string
    Workdir     string
}

type Result struct {
    Output string
    Steps  int
}
```

**理由**:

1. **已经能表达 xylem 的第一个任务**：instruction + workdir + gateway + token + model + maxsteps + events。xylem 不需要 confirm/human 模式、不需要 OutputPath、不需要自定义模板。
2. **API 稳定**：v0.0.1 是第一个公开版本，API 一旦发布就要守 SemVer。现在这套 API 足够小，未来加字段是 MINOR（向后兼容），删字段是 MAJOR（破坏性变更）。小 API 的维护成本低。
3. **避免过早抽象**：上面"库应该有"的三项（Limits、Whitelist、SystemTemplate）等到第一次真实接入出现痛点再加。加的时候是 MINOR，不是偷偷改。
4. **CLI 和库的职责清晰**：库只管"跑一个任务"，CLI 管"怎么和人交互、怎么保存结果"。这个边界在 v0.0.1 就定下来，未来不会乱。

## 实施路径

1. **v0.0.1**（当前）：用现有 API 打 tag。`cmd/heron/main.go` 不改，继续用 `buildAgent + a.Task`。
2. **v0.0.2（本切片 1c-3）**：把 `Mode`（yolo / confirm）提升进 `heron.Options`，由 `Options.Confirm` 回调承载审批。`human` 档留在 CLI。加 `Mode`、`Action` 两个导出类型和 `Options.Mode`/`Options.Confirm` 两个字段，均为向后兼容（零值 = yolo，老调用方零影响）。
3. **xylem 第一次接入**：xylem 调 `heron.Run`，发现需要 SystemTemplate。加 `Options.SystemTemplate string`，MINOR 版本。
4. **xylem 跑生产任务**：发现需要成本上限。加 `Options.Limits{MaxCost, WallTime}`，MINOR 版本。
5. **xylem 锁死 agent 行为**：发现需要白名单。加 `Options.Whitelist []string`，MINOR 版本。

每次加字段都是 MINOR，API 向后兼容，调用方不需要改代码。

## 为什么 1c-2 切片不改了

1c-2 的原计划是把 `cmd/heron/main.go` 改成薄壳，调 `heron.Run`。但这个任务的前提是"heron.Run 能覆盖 CLI 的所有功能"，而事实是 Run 缺 10 个字段。

如果强行改：
- **方案 A**（把 10 个字段塞进 Options）：API 被 CLI 的功能需求撑肿，v0.0.1 还没打就破坏了"小 API"的原则。
- **方案 B**（main 里留双路径）：CLI 仍走旧路径，`heron.Run` 在生产里零调用，等于白改。

**方案 C**（本文档）：不改 main.go，写文档分析缺口，明确 v0.0.1 的 API 边界。等 xylem 的真实需求驱动 API 演进。

## 总结

`heron.Options` 的缺口不是 bug，是设计决策：**库 API 按真正消费者（xylem）的需要长，不按 CLI 的功能表长**。v0.0.1 用现有 API 打 tag，未来加字段是 MINOR，不是偷偷改。CLI 和库的职责边界在 v0.0.1 就定下来：库管"跑任务"，CLI 管"交互和保存"。
