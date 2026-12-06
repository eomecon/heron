# 实现计划

基线：[mini-swe-agent](https://github.com/SWE-agent/mini-swe-agent) `main` = v2.4.6。
依据：`docs/advanced/v2_migration.md` 与 `src/minisweagent/{agents,models,environments,exceptions}.py`。
验证：`docs/xgo-notes.md` 里的探针已在 xgo v1.8.0 上实跑通过。

## 1. 上游 v2 的结构

v2 把「解析动作 / 格式化观察」从 Agent 下移到 Model，Agent 退化为协调者：

```
Agent ──query(messages)──▶ Model ──▶ 传输(chat/completions | responses) + 动作协议(toolcall | text)
  │                          ▲
  └──execute(actions)──▶ Env ─┘   bash -c，超时，stdout/returncode/exception_info
```

- Model 无状态：`cost`、`n_calls` 归 Agent。
- 三个动作协议：`litellm`（原生 tool calling，默认）、`litellm_textbased`（正则抓 ` ```mswea_bash_command ` 块）、`litellm_response`（OpenAI Responses API）。
- 异常一个家族（`exceptions.py`），基类 `InterruptAgentFlow`，都带 messages：`Submitted` / `LimitsExceeded` / `TimeExceeded` / `UserInterruption` / `FormatError`。
- `run()` 返回末条 exit 消息的 `extra`（含 `submission`、`exit_status`）。
- 轨迹以模型原生消息为底，只加 `extra`；`trajectory_format` 仍是 `mini-swe-agent-1.1`。
- CLI 支持多配置叠加与点号覆盖：`mini -c mini.yaml -c model.model_kwargs.temperature=0.5`。
- 交互三模式：`human` / `confirm` / `yolo`，外加 `whitelist_actions` 正则白名单。

## 2. 本仓库的结构

```
heron/
├── main.xgo            # CLI：heron "task"、-c 叠加、点号覆盖
├── agent.xgo           # 循环、限额、cost、save
├── agent_interactive.xgo  # human / confirm / yolo
├── model_openai.xgo    # chat/completions + tools=[bash]
├── action_toolcall.xgo # BASH_TOOL schema、解析、错误文案
├── action_text.xgo     # mswea_bash_command 正则（M4）
├── env_local.xgo       # exec.CommandContext + 超时 + 输出截断
├── errors.xgo          # InterruptAgentFlow 家族 → sentinel + errors.As
├── config.xgo          # goccy/go-yaml + text/template
└── config/*.yaml       # 从上游迁移
```

v2 的 protocol 基本等于 Go 的 interface：

```go
type Model interface {
    Query(messages []Message) (Message, error)
    FormatMessage(role, content string, extra map[string]any) Message
    FormatObservationMessages(action Message, outputs []map[string]any, vars Vars) []Message
    Serialize() map[string]any
    TemplateVars() Vars
}

type Environment interface {
    Execute(action map[string]any, cwd string) (map[string]any, error)
    Serialize() map[string]any
    TemplateVars() Vars
}
```

| 上游 v2 | 本仓库 |
|---|---|
| `agents/default.py` | `agent.xgo` |
| `agents/interactive.py` | `agent_interactive.xgo` |
| `models/litellm_model.py` | `model_openai.xgo` |
| `models/utils/actions_toolcall.py` | `action_toolcall.xgo` |
| `models/litellm_textbased_model.py` | `action_text.xgo` |
| `models/litellm_response_model.py` | `model_responses.xgo`（M4） |
| `environments/local.py` | `env_local.xgo` |
| `exceptions.py` | `errors.xgo` |
| jinja2 模板 | text/template + `tojson` / `head` / `tail` 自定义函数 |
| typer CLI | flag |

jinja2 是唯一无法机械照搬的部分：上游模板用了 `tojson`、`output.output[:5000]` 切片、`{%- if -%}`，模板文本需要重写一遍。

## 3. 里程碑

- **M1 骨架**：Model(openai + toolcall) / Env(local) / Agent(循环 + 限额 + cost) / 轨迹 JSON。探针已覆盖其中 80%。
- **M2 对齐 v2 语义**：`RepeatedFormatError` 计数、sentinel 家族、5000 + 5000 头尾截断、`get_template_vars` 合并顺序。
- **M3 CLI 与交互**：`-c` 多配置叠加、点号覆盖、human / confirm / yolo、`whitelist_actions`。
- **M4 扩展**：textbased 动作协议、Responses API、docker 环境、SWE-bench 批量跑分。

规模：核心 700–900 行；单二进制约 10MB；无 Python 运行时，不依赖 litellm。

## 4. 待定

1. 轨迹只保证 chat/completions 的 `content: str` + `extra` 形态（简单、可复用上游 inspector），还是一并兼容 Responses 端点的消息结构。
2. provider 只做 OpenAI 兼容（DeepSeek / OpenRouter / vLLM 都通），还是也做 Anthropic 原生 messages（cache control）。
3. 先做到 CLI 可用，还是先打通 SWE-bench 跑分闭环。
