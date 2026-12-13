# 命令行工具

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
