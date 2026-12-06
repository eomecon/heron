# heron

mini-swe-agent v2 的 XGo 实现：一个 bash 工具，一个循环。

状态：M1 / M2 完成，M3 部分完成（缺 `human` 模式），可跑真实 provider。

## 用法

```bash
xgo build -o heron .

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
| `human` | 未实现 |

`confirm` 需要终端；没有终端时直接退出，不会静默执行。`whitelist_actions` 里的模式（如 `ls`、`cat *`、`git diff*`）跳过询问。

## 配置

`config/mini.yaml` 是完整示例，关键项：

```yaml
agent:
  step_limit: 0            # 0 = 不限
  cost_limit: 3.0          # 超过即停（USD）
  max_consecutive_format_errors: 3
  mode: confirm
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
find . -name xgo_autogen.go -delete   # 改过 struct 后必做
xgo go ./...                          # 全量类型检查
xgo test ./internal/...
```

## 文档

- [实现计划](docs/plan.md)
- [XGo 实测笔记](docs/xgo-notes.md)
