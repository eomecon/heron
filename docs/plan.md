# 实现计划

基线：[mini-swe-agent](https://github.com/SWE-agent/mini-swe-agent) `main` = v2.4.6。
依据：`docs/advanced/v2_migration.md` 与 `src/minisweagent/{agents,models,environments,exceptions}.py`。
验证：`docs/xgo-notes.md` 的探针与 `xgo test ./internal/...` 全部在 xgo v1.8.0 上实跑通过。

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
├── cmd/heron/main.go           # CLI：任务、-c 叠加、-o 点号覆盖、-mode
├── go.mod
├── cmd/heron/bench.go          # heron bench 子命令：批量跑分的 flag 与入口
├── scripts/
│   └── verify-docker.sh        # 真 daemon 验证：容器生命周期、状态持久化、清理
├── config/
│   ├── mini.yaml               # 单任务默认配置
│   └── swebench.yaml           # SWE-bench 批量配置（含实例字段模板）
├── docs/
│   ├── plan.md
│   └── xgo-notes.md
└── internal/
    ├── msg/msg.xgo             # Message = map[string]any，extra 隔离，Wire() 剥离
    ├── flow/flow.xgo           # InterruptAgentFlow 家族 → 类型断言取 messages
    ├── action/action.xgo       # BASH_TOOL schema、toolcall 解析、观察消息截断
    ├── action/text.xgo         # text 协议：正则抓 ```mswea_bash_command 块
    ├── action/responses.xgo    # Responses API：扁平工具 schema、function_call 解析、input 展开
    ├── model/chat.xgo          # chat/completions + tools=[bash]，cost，重试
    ├── model/responses.xgo     # /responses：input items、扁平 tools、usage 字段映射
    ├── env/env.xgo             # exec + 超时 + 组杀 + 输出合并 + 提交识别
    ├── config/config.xgo       # goccy/go-yaml 严格解析 + 点号覆盖
    ├── prompt/prompt.xgo       # 系统 / 实例 / 格式错误模板
    ├── agent/parser.xgo        # 动作协议接缝：toolcall / text / responses
    ├── dataset/dataset.xgo     # SWE-bench 加载（本地 JSONL 或 HF datasets-server）、筛选切片
    ├── env/docker.xgo          # 一容器一实例：docker run -d + 每条命令 docker exec
    ├── bench/store.xgo         # preds.json 合并写、exit_status 统计、增量跳过
    ├── bench/runner.xgo        # worker 池、逐实例隔离、panic 兜底
    └── agent/agent.xgo         # 循环、限额、format error 计数、确认钩子、轨迹
```

v2 的 protocol 基本等于 Go 的 interface：

```go
type Model interface {
    Query(msgs []msg.Message) (msg.Message, error)
    Name() string
    TemplateVars() map[string]any
    Serialize() map[string]any
}

type Environment interface {
    Execute(action map[string]any) env.Output
    TemplateVars() map[string]any
    Serialize() map[string]any
}
```

| 上游 v2 | 本仓库 |
|---|---|
| `agents/default.py` | `internal/agent/agent.xgo` |
| `agents/interactive.py` | `internal/agent/agent.xgo` 的 `Confirm` / `OnExitAsk` / `HumanPrompt` 钩子 |
| `models/litellm_model.py` | `internal/model/chat.xgo` |
| `models/utils/actions_toolcall.py` | `internal/action/action.xgo` |
| `models/litellm_textbased_model.py` | `internal/action/text.xgo` + `internal/agent/parser.xgo` |
| `models/utils/actions_text.py` | `internal/action/text.xgo` |
| `models/litellm_response_model.py` | `internal/model/responses.xgo` + `internal/action/responses.xgo` |
| `environments/local.py` | `internal/env/env.xgo` |
| `exceptions.py` | `internal/flow/flow.xgo` |
| jinja2 模板 | 自写渲染器，`{{key}}` 与 `${key}` 都接受 |
| typer CLI | `flag` + `flag.Var` |

三处有意的偏离：

1. **入口不是 cobra Classfile。** `xcmd` 的 `flag:` 只认 bool/string/int/float64，可重复的 `-c`（`[]string`）会让它启动即 panic。改用普通 `.xgo` + `flag.Var`，行为一致且不受限。详见 `docs/xgo-notes.md` 2.4。
2. **模板用 `{{key}}`。** XGo 在原始字符串里先插值再转义，`${task}` 无法写成字面量，会被当表达式报 `undefined: task`。渲染器两种都认，YAML 里写哪种都行。详见 2.5。

3. **动作协议与传输分层。** 上游把协议解析写在 Model 里，这里抽成 `ActionParser` 接口（`Parse` / `Observe` / `ErrorMsg`），因为 Responses API 不仅解析不同，**观察消息和纠错消息的 JSON 形状也不同**（`function_call_output` 对 tool 消息，`{type:message, content:[{type:input_text}]}` 对用户回合）。协议决定形状，传输只管收发。

jinja2 仍是唯一无法机械照搬的部分：上游模板用了 `tojson`、`output.output[:5000]` 切片、`{%- if -%}`。这里的做法是把截断和 JSON 转义放进代码（`action.observationText`），模板只负责静态文案。

## 3. 里程碑

- **M1 骨架（已完成）**：Model(openai + toolcall) / Env(local) / Agent(循环 + 限额 + cost) / 轨迹 JSON。
- **M2 对齐 v2 语义（已完成）**：`RepeatedFormatError` 计数、错误家族、5000 + 5000 头尾截断、模板变量合并顺序、格式错误时丢弃坏消息只留纠正文案。
- **M3 CLI 与交互（已完成）**：`-c` 多配置叠加、`-o` 点号覆盖、human / confirm / yolo、`whitelist_actions`、`confirm_exit`。
- **M4 扩展（已完成）**：textbased 动作协议（`-protocol text`）、Responses API（`-protocol responses`）、docker 环境（`-env docker`）、SWE-bench 批量跑分（`heron bench`）。

规模：约 5000 行 `.xgo`（含测试），114 个用例；单二进制约 11MB；无 Python 运行时，不依赖 litellm、datasets。

## 4. 测试

```bash
find . -name xgo_autogen.go -delete   # 改过 struct 后必做
xgo test ./internal/...
```

docker 分两层验证：单元测试用假 `docker` 二进制断言 argv 构造（run/exec/rm、`-w`、`-e`、退出码、超时），`scripts/verify-docker.sh` 则对真 daemon 验证容器生命周期与跨 exec 状态持久化。

覆盖：动作解析（正常 / 无调用 / 未知工具 / 长输出截断）、循环（提交 / 重复格式错 / 步数上限 / 成本上限 / 确认拒绝 / 白名单）、环境（输出合并 / 超时 / 环境变量 / cwd / 提交识别）、配置（默认值 / 叠加 / 覆盖 / 非法输入 / 未知字段）、消息（extra 隔离 / 写时复制 / Wire 剥离）、模型（tool_calls / cost / 重试 / 401 不重试 / 坏 JSON / key 来源 / 序列化不含密钥）、错误家族。

## 5. 待定

1. 轨迹只保证 chat/completions 的 `content: str` + `extra` 形态（简单、可复用上游 inspector），还是一并兼容 Responses 端点的消息结构。
2. provider 只做 OpenAI 兼容（DeepSeek / OpenRouter / vLLM 都通），还是也做 Anthropic 原生 messages（cache control）。
3. 先做到 CLI 可用，还是先打通 SWE-bench 跑分闭环。
4. 流式响应：目前都是非流式，长任务的体感延迟靠超时兜底。
5. 跑分闭环只做到「产出 preds.json」，官方 harness 的评测（应用 test_patch、跑 FAIL_TO_PASS）仍由上游脚本执行。
