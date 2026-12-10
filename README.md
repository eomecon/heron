# heron

mini-swe-agent v2 的 Go 实现：一个 bash 工具，一个循环。

状态：M1–M4 完成。单任务、三种动作协议、两种传输、docker 沙箱、SWE-bench 批量跑分都已可用。

## 用法

```bash
go build -o heron ./cmd/heron

# 任务作为位置参数
./heron "修复失败的测试"

# 多配置叠加，后者覆盖前者
./heron -c config/mini.yaml -c my.yaml "任务"

# 点号覆盖
./heron -c config/mini.yaml -o model.temperature=0.5 -o agent.step_limit=20 "任务"

# 只看合并后的配置
./heron -c config/mini.yaml -o model.name=deepseek-chat -print-config "任务"
```

密钥从环境变量读取，不写进配置：

```bash
export DEEPSEEK_API_KEY=...
```

## 三种模式

| 模式 | 行为 |
|---|---|
| `confirm`（默认） | 每条命令执行前问一次，回车确认，输入文字则拒绝并把文字回给模型 |
| `yolo` | 不询问，直接执行 |
| `human` | 由人敲命令，不查模型；空行退出 |

`confirm` 和 `human` 需要终端；没有终端时直接退出，不会静默执行。`whitelist_actions` 里的模式（如 `ls`、`cat *`、`git diff*`）跳过询问。

## 动作协议

| 协议 | 参数 | 说明 |
|---|---|---|
| `toolcall`（默认） | `-protocol toolcall` | 原生 function calling，模型返回 `tool_calls` |
| `text` | `-protocol text` | 模型返回 ` ```mswea_bash_command ` 围栏块，正则抓取 |
| `responses` | `-protocol responses` | OpenAI Responses API，`function_call` 项 + 扁平工具 schema |

text 协议要求回复里**恰好一个**围栏块；零个或多个都算格式错误，会回灌纠正文案。自定义正则用 `-pattern` 或配置项 `agent.action_pattern`。

`responses` 会自动切到 `/responses` 端点；也可用 `-o model.transport=responses` 单独指定传输，不动动作协议。两种传输共用同一套限额、观察截断和轨迹格式。

## 配置

`config/mini.yaml` 是完整示例，关键项：

```yaml
agent:
  step_limit: 0            # 0 = 不限
  cost_limit: 3.0          # 超过即停（USD）
  max_consecutive_format_errors: 3
  mode: confirm
  action_protocol: toolcall
  whitelist_actions:
    - "ls"
    - "cat *"

model:
  name: deepseek-chat
  base_url: https://api.deepseek.com
  api_key_env: DEEPSEEK_API_KEY
  price_input: 0.27        # USD / 1M tokens
  price_output: 1.10

environment:
  timeout: 30              # 单条命令秒数，超时组杀
```

轨迹写到 `agent.output_path`，格式为 `mini-swe-agent-1.1`，可直接用上游 inspector 打开。

## 开发

```bash
make build        # 编译到 ./heron
make test         # 单元测试
make check        # 提交前：fmt-check + vet + test + lint
make fmt          # 格式化
```

`make lint` 跑 golangci-lint。**golangci-lint 必须用与 `go.mod` 相同的 Go 版本构建**，否则它会拒绝加载配置：

```
Error: the Go language version (go1.26) used to build golangci-lint
is lower than the targeted Go version (1.27)
```

官方预编译包固定用旧 Go，装一次源码版即可：

```bash
make lint-install
```

## 文档

- [实现计划](docs/plan.md)
- [XGo 实测笔记](docs/xgo-notes.md)

## 批量跑分

```bash
# 拉取 SWE-bench Lite 的前 5 条，在 docker 沙箱里跑
export DEEPSEEK_API_KEY=...
./heron bench -c config/swebench.yaml -subset lite -slice 0:5 -env docker -w 2 -out runs/lite

# 先看会选哪些实例、配置是否对
./heron bench -c config/swebench.yaml -subset lite -slice 0:5 -out /tmp/x -redo-existing -w 0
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

数据集来源支持三种：`-subset lite`（走 Hugging Face datasets-server，无需 Python）、`-subset ./inst.jsonl`（本地 JSONL）、`-subset ./inst.json`（JSON 数组）。实例字段（`instance_id`、`repo`、`base_commit`、`problem_statement` 等）可在配置模板里用 `{{field}}` 引用。

### 选实例

```bash
# 正则匹配 instance_id
./heron bench -subset lite -filter '^django__' "..."

# expr 表达式，可用全部数据集字段（repo/instance_id/problem_statement/...）
./heron bench -subset lite -filter-expr 'repo contains "django"' "..."

# 两个过滤叠加：expr 先跑，正则再作用于剩下的
./heron bench -subset lite -filter-expr 'repo contains "django"' -filter '^django__django-1' "..."
```

`-filter-expr` 用 [expr](https://expr-lang.org/) 语法。表达式里的字段名就是数据集字段名；写错字段名不会报错，只是不匹配任何实例（选出来是空的）。

`-env local` 会在本机直接执行，只适合验证流程；真正跑分需要 docker，且首次拉取镜像较慢（`pull_timeout` 默认 300 秒）。

docker 容器在实例结束时删除；`forward_env` 只转发宿主上确实存在的变量。镜像名默认按 SWE-bench 约定从 instance id 推导（`__` → `_1776_`），数据集里带 `image_name` 字段时以它为准。

### 验证 docker 链路

```bash
./scripts/verify-docker.sh              # busybox，约 4MB
./scripts/verify-docker.sh alpine:3.20  # 任意带 sh 的镜像
```

脚本会检查：daemon 可达、容器能起、退出码透传、stderr 合并、**跨 exec 的状态与文件修改保留**、提交标记识别、cwd 生效、退出后容器被删除。单元测试只用假 `docker` 二进制验证 argv，这个脚本才碰真 daemon。
