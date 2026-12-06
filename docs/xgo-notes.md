# XGo 实测笔记

2026-12-06，xgo v1.8.0 / go1.27.4 / macOS arm64。所有结论来自实际编译运行，不是文档摘抄。

## 1. 第三方依赖的固定流程

```bash
xgo mod init heron
xgo get github.com/goccy/go-yaml@latest   # 必须带版本，否则可能静默失败
xgo run .                                  # 首次会报错，但会生成 xgo_autogen.go
go mod tidy                                # 有了 autogen 才能补全 go.sum
xgo run .                                  # 这次正常
```

原因：`xgo` 在加载依赖前要先 `packages.Load`，此时项目里没有任何 `.go` 文件，`go mod tidy` 会把依赖当未使用删掉；而首次 `xgo run` 已经把 `xgo_autogen.go` 落盘，tidy 才有东西可看。

## 2. 已知坑

**`gopkg.in/yaml.v3` 在 xgo v1.8 下无法加载。**

```
main.xgo:5:2: go: gopkg.in/check.v1@...: missing go.sum entry for go.mod file
main.xgo:11:1: undefined: yaml
```

go.sum 里已经写了 check.v1 的两行也没用；`GOFLAGS=-mod=mod` 会让它去改模块缓存里的 go.mod，报 `permission denied`。换 `github.com/goccy/go-yaml` 后一切正常。

结论：**YAML 用 goccy，不用 yaml.v3。** 依赖总数控制在 stdlib + goccy。

## 3. 已验证可用（探针实跑输出）

```
[config] step_limit=7 cost_limit=3.0 model=deepseek-chat temp=0.2
[env] code=3 out="hello"
[loop] submitted after 2 calls, cost≈$0.000330
```

| 能力 | 验证方式 |
|---|---|
| YAML 配置解析 | goccy/go-yaml v1.19.2，嵌套 struct 与 `map[string]any` |
| bash 执行 + 退出码 | `exec.CommandContext("bash","-c",cmd)`，`exit 3` 取到 3 |
| 超时 | `context.WithTimeout` 包住 exec |
| OpenAI 兼容请求 | JSON 请求体（`model` / `messages` / `tools`）序列化 |
| tool_calls 解析 | 假服务返回 `tool_calls[].function.arguments`，反序列化取 `command` |
| 观察消息回灌 | `{"returncode":3,"output":"hello"}` 拼装后追加 messages |
| 提交识别 | 输出包含 `COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT` 即结束 |
| 成本累计 | 读 `usage.prompt_tokens/completion_tokens` 累加 |

## 4. 尚未验证

- SSE 流式响应（`text/event-stream` 逐行解析）——stdlib 能做，没写探针。
- `httptest` 之外的真实 provider 联调（需要 key）。
- 长输出截断的性能（5000 + 5000 字符切片无风险）。
- XGo 语法糖（`!` 错误传播、`=>` lambda、字符串插值）在正式代码里的实际收益，探针只用了基础语法。

## 5. 附录：探针源码

实跑用的探针（临时目录里跑的，`xgo mod init probe && xgo get github.com/goccy/go-yaml@latest` 后即可运行）：

```go
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

type config struct {
	Agent struct {
		StepLimit int     `yaml:"step_limit"`
		CostLimit float64 `yaml:"cost_limit"`
	} `yaml:"agent"`
	Model struct {
		ModelName   string         `yaml:"model_name"`
		ModelKwargs map[string]any `yaml:"model_kwargs"`
	} `yaml:"model"`
}

// run 是一次 bash 动作，相当于 LocalEnvironment.execute
func run(cmd string, timeout time.Duration) (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bash", "-c", cmd).CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}

// chat 是 agent 需要读的那部分 OpenAI 兼容响应
type chat struct {
	Choices []struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Function struct {
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func main() {
	var cfg config
	yaml.Unmarshal([]byte("agent:\n  step_limit: 7\n  cost_limit: 3.0\nmodel:\n  model_name: deepseek-chat\n  model_kwargs:\n    temperature: 0.2\n"), &cfg)
	fmt.Printf("[config] step_limit=%d cost_limit=%.1f model=%s temp=%v\n",
		cfg.Agent.StepLimit, cfg.Agent.CostLimit, cfg.Model.ModelName, cfg.Model.ModelKwargs["temperature"])

	out, code := run("echo hello; exit 3", 5*time.Second)
	fmt.Printf("[env] code=%d out=%q\n", code, strings.TrimSpace(out))

	// 假模型：第一轮给一个 bash tool call，第二轮给提交
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		json.Unmarshal(body, &req)
		n := len(req["messages"].([]any))
		w.Header().Set("Content-Type", "application/json")
		if n < 4 {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"let me look","tool_calls":[{"id":"c1","function":{"name":"bash","arguments":"{\"command\":\"ls\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"done","tool_calls":[{"id":"c2","function":{"name":"bash","arguments":"{\"command\":\"echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\"}"}}]}}],"usage":{"prompt_tokens":200,"completion_tokens":20}}`)
	}))
	defer srv.Close()

	msgs := []map[string]any{
		{"role": "system", "content": "You are a helpful assistant that can interact with a computer."},
		{"role": "user", "content": "Please solve this issue: fix the failing test"},
	}
	calls, cost := 0, 0.0
	for step := 0; step < 5; step++ {
		calls++
		payload, _ := json.Marshal(map[string]any{"model": cfg.Model.ModelName, "messages": msgs})
		resp, err := http.Post(srv.URL, "application/json", bytes.NewReader(payload))
		if err != nil {
			fmt.Println("[model] error:", err)
			return
		}
		var c chat
		json.NewDecoder(resp.Body).Decode(&c)
		resp.Body.Close()
		cost += float64(c.Usage.PromptTokens+c.Usage.CompletionTokens) * 1e-6
		m := c.Choices[0].Message
		msgs = append(msgs, map[string]any{"role": "assistant", "content": m.Content})
		for _, tc := range m.ToolCalls {
			var args struct{ Command string }
			json.Unmarshal([]byte(tc.Function.Arguments), &args)
			o, rc := run(args.Command, 30*time.Second)
			msgs = append(msgs, map[string]any{"role": "tool", "content": fmt.Sprintf(`{"returncode":%d,"output":%q}`, rc, strings.TrimSpace(o))})
			if strings.Contains(o, "COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT") {
				fmt.Printf("[loop] submitted after %d calls, cost≈$%.6f\n", calls, cost)
				return
			}
		}
	}
	fmt.Println("[loop] ended without a submission")
}
```

