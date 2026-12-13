# 不做的事

- 只有 bash 一种工具：没有内置文件编辑、搜索工具，没有 MCP。
- 没有 Web UI，没有多 agent 编排。
- 不做模型适配层（不用 litellm）：只要求 OpenAI 兼容的 chat/completions 或 responses 接口。
- 不内置评分：`preds.json` 交给 SWE-bench 官方 harness。
- `-env local` 没有隔离，不是跑分环境。
