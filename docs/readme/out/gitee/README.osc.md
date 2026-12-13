# heron

[![star](https://gitee.com/eomecon/heron/badge/star.svg?theme=dark)](https://gitee.com/eomecon/heron/stargazers)
[![go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?style=flat-square)](go.mod)
[![license MIT](https://img.shields.io/badge/license-MIT-blue?style=flat-square)](LICENSE)

模型每轮发一条 bash 命令，heron 执行并把输出回灌，直到任务提交或触到限额。可以当命令行工具用，也可以作为 Go 库嵌进自己的程序；附带 SWE-bench 批量跑分。

[作为命令行工具](#命令行工具) · [作为 Go 库](#作为-go-库) · [批量跑分](#swe-bench-批量跑分) · [配置](config/mini.yaml) · [文档](#文档)

```console
$ heron -c config/mini.yaml -print-config "修复失败的测试"
task: 修复失败的测试
agent.step_limit: 0
agent.cost_limit: 3.00
agent.mode: confirm
agent.output_path: 
agent.action_protocol: toolcall
model.transport: 
model.name: deepseek-chat
model.base_url: https://api.deepseek.com
model.api_key_env: DEEPSEEK_API_KEY
model.temperature: 0
environment.timeout: 30
```

语义对齐 [mini-swe-agent](https://github.com/SWE-agent/mini-swe-agent) v2：Agent 只做循环，动作解析与观察格式化在 Model 侧；轨迹格式 `mini-swe-agent-1.1`，可直接用上游 inspector 打开。运行时不依赖 Python。

## 安装

命令行工具（Go 1.27+，需要可用的 `bash`）：

```bash
go install github.com/eomecon/heron/cmd/heron@latest
```

作为库引用：

```bash
go get github.com/eomecon/heron
```

从源码构建 CLI：

```bash
git clone https://gitee.com/eomecon/heron.git && cd heron
make build      # 产出 ./heron
```

## 命令行工具

密钥只从环境变量读取，不写进配置文件：

```bash
export DEEPSEEK_API_KEY=...

# 任务作为位置参数；confirm 模式下每条命令执行前问一次
heron -c config/mini.yaml "修复 pkg/parser 里失败的测试"

# 多配置叠加，后者覆盖前者
heron -c config/mini.yaml -c config/local.yaml "任务"

# 点号覆盖单项
heron -c config/mini.yaml -o model.temperature=0.5 -o agent.step_limit=20 "任务"
```

`config/mini.yaml` 指向 DeepSeek；换任意 OpenAI 兼容端点只需改 `model.base_url`、`model.name` 和 `model.api_key_env`。`confirm` 模式回车放行一条命令，输入文字则拒绝并把文字回给模型；`whitelist_actions` 命中的命令（默认 `ls`、`cat *`、`git status`、`git diff*`、`pwd`）不问。

### 三种模式

| 模式 | 行为 |
|---|---|
| `confirm`（默认） | 每条命令执行前问一次，回车确认，输入文字则拒绝并把文字回给模型 |
| `yolo` | 不询问，直接执行 |
| `human` | 由人敲命令，不查模型；空行退出 |

`confirm` 和 `human` 需要终端；没有终端时直接退出，不会静默执行。

### 动作协议

| 协议 | 参数 | 说明 |
|---|---|---|
| `toolcall`（默认） | `-protocol toolcall` | 原生 function calling，模型返回 `tool_calls` |
| `text` | `-protocol text` | 模型返回 ` ```mswea_bash_command ` 围栏块，正则抓取 |
| `responses` | `-protocol responses` | OpenAI Responses API，`function_call` 项 + 扁平工具 schema |

`text` 协议要求回复里恰好一个围栏块，零个或多个都算格式错误，会回灌纠正文案；连续格式错误超过 `agent.max_consecutive_format_errors` 即终止。自定义正则用 `-pattern` 或 `agent.action_pattern`。`responses` 自动切到 `/responses` 端点，也可用 `-o model.transport=responses` 单独指定传输、不动动作协议。

### 限额与轨迹

| 配置项 | 含义 |
|---|---|
| `agent.step_limit` | 最多几步，`0` 不限（`bench` 配置默认 250） |
| `agent.cost_limit` | 花费上限，USD；由 `model.price_input` / `price_output`（USD / 1M tokens）累加 |
| `agent.wall_time_limit_seconds` | 墙钟上限，`0` 不限 |
| `agent.output_path` | 轨迹写入路径；每轮覆盖写，`info` 里带 `exit_status`、`submission`、`model_stats` |

## 作为 Go 库

`heron.Run` 把整个循环收进一次调用，默认客户端走任意 OpenAI 兼容网关；网关地址与设备令牌进 `Options`，厂商密钥留在网关侧。

```go
res, err := heron.Run(ctx, heron.Task{Instruction: "修复失败的测试"},
    heron.Options{
        Gateway:  "https://gw.example.com/v1",
        Token:    "device-token",
        MaxSteps: 20,
        OnEvent:  func(e heron.Event) { fmt.Println(e.Kind, e.Detail) },
    })
```

- 换模型：`Options.Model`；想完全自管模型调用：实现 `Client` 接口（`Query([]Message) (Message, error)`）传给 `Options.Client`，此时 `Gateway` / `Token` / `Model` 都被忽略。
- 要人确认每条命令：`Mode: heron.ModeConfirm` 配 `Confirm` 回调（`Action.Kind` 固定 `shell`，`Action.Target` 是命令文本）；只写了 `ModeConfirm` 没给回调会在发请求前直接报错，不会静默降级成 yolo。
- 自定义客户端要靠 `tool_calls` 触发执行时，必须放在返回 `Message` 的顶层并按 OpenAI 形状给出，`arguments` 是 JSON 字符串。完整契约见[包文档](https://pkg.go.dev/github.com/eomecon/heron)。

可运行的例子：[examples/run](examples/run/main.go)。

## SWE-bench 批量跑分

```bash
# 拉取 Lite 前 5 条，在 docker 沙箱里跑，2 并发
export DEEPSEEK_API_KEY=...
heron bench -c config/swebench.yaml -subset lite -slice 0:5 -env docker -w 2 -out runs/lite
```

产物：

```
runs/lite/
├── preds.json                       # SWE-bench harness 直接读的预测
├── exit_statuses.json               # 每个结束状态的计数与实例列表
└── <instance_id>/
    └── <instance_id>.traj.json      # 单实例完整轨迹
```

`preds.json` 是累加写的：中途中断或分次跑，已完成的实例不会丢；重跑默认跳过已有预测，要重做加 `-redo-existing`。

数据集来源三种：`-subset lite`（Hugging Face datasets-server，无需 Python）、`-subset ./inst.jsonl`、`-subset ./inst.json`。实例字段（`instance_id`、`repo`、`base_commit`、`problem_statement` 等）可在配置模板里用 `{{field}}` 引用。

### 选实例

```bash
# 正则匹配 instance_id
heron bench -subset lite -filter '^django__'

# expr 表达式，可用全部数据集字段；字段名写错只是选不出实例，不报错
heron bench -subset lite -filter-expr 'repo contains "django"'

# 两个叠加：expr 先跑，正则再作用于剩下的
heron bench -subset lite -filter-expr 'repo contains "django"' -filter '^django__django-1'
```

### docker 沙箱

一实例一容器：`docker run -d` 起、每条命令 `docker exec`、实例结束删除。镜像名默认按 SWE-bench 约定从 instance id 推导（`__` → `_1776_`），数据集带 `image_name` 字段时以它为准。首次拉镜像较慢，`environment.pull_timeout` 默认 300 秒；`forward_env` 只转发宿主上确实存在的变量。`-env local` 在本机直接执行，只适合验证流程。

单元测试用假 `docker` 二进制只验证 argv；要碰真 daemon 用这个脚本，它检查容器能起、退出码透传、stderr 合并、跨 exec 的状态与文件修改保留、提交标记识别、cwd 生效、退出后容器被删除：

```bash
./scripts/verify-docker.sh              # busybox，约 4MB
./scripts/verify-docker.sh alpine:3.20  # 任意带 sh 的镜像
```

## 不做的事

- 只有 bash 一种工具：没有内置文件编辑、搜索工具，没有 MCP。
- 没有 Web UI，没有多 agent 编排。
- 不做模型适配层（不用 litellm）：只要求 OpenAI 兼容的 chat/completions 或 responses 接口。
- 不内置评分：`preds.json` 交给 SWE-bench 官方 harness。
- `-env local` 没有隔离，不是跑分环境。

## 开发

```bash
make build   # 编译到 ./heron
make test    # 单元测试
make check   # 提交前：fmt-check + vet + test + lint
```

`make lint` 要求 golangci-lint 与 `go.mod` 的 Go 版本一致，官方预编译包固定用旧 Go，装一次源码版：`make lint-install`。

## 文档

- [实现计划](docs/plan.md)：上游 v2 的结构与本仓库的对应关系、各包职责
- [库与 CLI 的职责边界](docs/library-gap.md)：`Options` 还缺什么、为什么
- [XGo 笔记](docs/xgo-notes.md)：语言相关的探针与结论

## AI 辅助说明

本项目由 AI 辅助开发（代码、文档、测试）。使用时请自行检查与验证，AI 生成内容可能存在错误或不完整。

## License

[MIT](LICENSE)
