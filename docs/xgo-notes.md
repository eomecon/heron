# XGo 实测笔记

2026-12-06，xgo v1.8.0 / go1.27.4 / macOS arm64。所有结论来自实际编译运行，不是文档摘抄。

## 1. 第三方依赖的固定流程

```bash
xgo mod init github.com/eomecon/heron
xgo get github.com/goccy/go-yaml@latest   # 必须带版本，否则可能静默失败
xgo run .                                  # 首次会报错，但会生成 xgo_autogen.go
go mod tidy                                # 有了 autogen 才能补全 go.sum
xgo run .                                  # 这次正常
```

原因：`xgo` 在加载依赖前要先 `packages.Load`，此时项目里没有任何 `.go` 文件，`go mod tidy` 会把依赖当未使用删掉；而首次 `xgo run` 已经把 `xgo_autogen.go` 落盘，tidy 才有东西可看。

## 2. 已知坑

### 2.1 `gopkg.in/yaml.v3` 无法加载

```
main.xgo:5:2: go: gopkg.in/check.v1@...: missing go.sum entry for go.mod file
main.xgo:11:1: undefined: yaml
```

go.sum 里已经写了 check.v1 的两行也没用；`GOFLAGS=-mod=mod` 会让它去改模块缓存里的 go.mod，报 `permission denied`。换 `github.com/goccy/go-yaml` 后一切正常。

结论：**YAML 用 goccy，不用 yaml.v3。** 依赖总数控制在 stdlib + goccy。

### 2.2 `xgo_autogen.go` 是缓存，改结构必删

改了 `.xgo` 里的 struct 字段后，`xgo build` 会继续用旧的 autogen，报出一堆误导性错误（字段已删仍说 `undefined`，或字段名已改仍认旧的）。

```bash
find . -name xgo_autogen.go -delete && xgo build ./...
```

这条踩了三次，必须当成固定动作。

### 2.3 `xgo go build ./...` 参数错位

```
open /src/build: no such file or directory
```

`xgo go build` 把 `build` 当包路径。全量检查用 `xgo go ./...`，出产物用 `xgo build -o out ./cmd/heron`。

### 2.4 cobra Classfile 的 `flag:` 只认四种类型

`xcmd/classfile.go` 的 `handleFlags` 只处理 `bool / string / int / float64`：

```
unsupported flag type `main.multiFlag` for field `Cfg`
```

`[]string` 字段（可重复的 `-c`）会在启动时 panic。需要重复参数时用普通 `.xgo` + `flag.Var` 实现 `flag.Value`，那套完全正常（实测 `-c a.yaml -c b.yaml` 两次都收到）。

### 2.5 原始字符串里的 `${...}` 无法转义

```xgo
a := `x \${1+1} y`   // 输出 x \2 y —— 反斜杠留下了，插值照样发生
```

编译器先在原始字符串里插值、再处理转义，所以模板里的 `${task}` 会被当表达式，报 `undefined: task`。**prompt 模板占位符改用 `{{key}}`**，渲染器同时接受两种写法。

### 2.6 切片字面量的类型推断

`out := []` 推断为 `[]any`，返回 `[]string` 或 `[]map[string]any` 时报：

```
cannot use out (type []interface{}) as type []map[string]interface{}
```

需要具体元素类型时写 `make([]T, 0, n)`。

### 2.7 同目录多文件的 `main`

每个 `.xgo` 的顶层语句都生成一个 `func main()`，同包放两个含顶层语句的文件会 `main redeclared`。函数定义可拆文件，顶层语句只能一个文件有。

### 2.8 测试文件名与 `-run`

`*_test.xgo` 正常参与 `xgo test`。但 `xgo test ./pkg -run TestX` 会把 `-run` 当包路径（`open /src/-run`），过滤只能用 `go test` 或拆文件。

### 2.9 只有 role=="exit" 能终止循环

循环的退出条件是末条消息 `role == "exit"`。任何「中断」类错误（`UserInterruption` / `FormatError` / 限额）只追加消息、不设 exit，所以它们之后循环会继续跑。

human 模式下用户敲空行想退出时，若只抛 `UserInterruption`，程序会立刻再问一次，形成死循环（实测 `xgo test` 挂死 180s 才被打断）。正确做法是抛 `Submitted`，让 exit 消息落盘。

### 2.10 命名 map 类型的断言会失败

```xgo
type Message map[string]any
m := Message{"role": "user"}

_, ok := any(m).(map[string]any)   // ok == false
```

`Message` 是**命名类型**，不是 `map[string]any` 的别名，所以 `.(map[string]any)` 断言失败。实测后果：`FlattenMessages` 里 `stripExtraAny(m)` 静默返回原值，`extra` 被带进请求体，Responses 端点收到不认识的字段。

两种写法都行：

```xgo
stripExtraMap(map[string]any(m))   // 显式转换，推荐
```

JSON 反序列化出来的则是普通 `map[string]any`，所以同一个字段在内存里和重新加载后类型不同，接收侧要做双分支。

### 2.11 模板替换必须单遍

```xgo
for k, v in vars {
    out = strings.ReplaceAll(out, "{{"+k+"}}", toText(v))
}
```

逐 key 调用 `ReplaceAll` 是**多遍扫描**：前一个替换的结果会被后一个 key 再扫一次。数据是 SWE-bench 的 issue 正文，里面常有 `{{...}}` 形式的代码片段，会被误替换。

改成 `regexp.ReplaceAllStringFunc` 一次扫描，替换文本不再回扫：

```xgo
var slotPattern = regexp.MustCompile(`\{\{[A-Za-z0-9_.]+\}\}|\$\{[A-Za-z0-9_.]+\}`)
out := slotPattern.ReplaceAllStringFunc(tpl, func(slot string) string { ... })
```

未知 key 原样保留，让拼写错误可见而不是静默变空。

### 2.12 Domain Text 的导入路径

```xgo
import "github.com/goplus/xgo/encoding/json"
```

写 `import "json"` 会报 `package json is not in std`。Domain Text 编成 `json.New(...)`，包内必须有 `func New(string)`。


## 3. 已验证可用（探针实跑输出）

```
[config] step_limit=7 cost_limit=3.0 model=deepseek-chat temp=0.2
[env] code=3 out="hello"
[loop] submitted after 2 calls, cost≈$0.000330
```

### 3.1 语言层

| 能力 | 写法 | 备注 |
|---|---|---|
| 结构体字面量 | `Point{X: 1, Y: 2}` | 字段名可省 |
| 极简字面量 | `[1, 2, 3]` / `{"k": 1}` | 目标类型明确时可用；`[]` / `{}` 推断为 any 系 |
| 错误传播 | `v := f()!` | 失败即 panic |
| 错误返回 | `v := f()?` | 失败时把 error 交给调用者 |
| 默认值 | `v := f() ?: 0` | 失败取默认值 |
| 迭代 | `for v in xs` / `for k, v in m` / `for i in :n` | 单变量绑值 |
| 字符串插值 | `"a=${x} b=${y}"` | 双引号与反引号都支持 |
| 具名接口 | `type Model interface { Query(...) }` | 与 Go 一致 |
| 嵌入结构体 | `type Submitted struct { *InterruptAgentFlow }` | 配合 `errors.As` 正常 |
| map 别名 + 方法 | `type Message map[string]any` | 方法可写在别名上，`m["k"]` 直接可用 |
| 可选参数 | `func f(name string, suffix string?)` | 省略取零值，非零默认值自己判断 |

### 3.2 运行时层

| 能力 | 验证方式 |
|---|---|
| YAML 配置解析 | goccy/go-yaml v1.19.2，嵌套 struct + `yaml.Strict()` 拒未知字段 |
| bash 执行 + 退出码 | `exec.CommandContext("bash","-c",cmd)`，`exit 3` → 3 |
| 超时 + 组杀 | `cmd.Cancel` + `syscall.Kill(-pid, SIGKILL)`，子进程不残留 |
| 环境变量合并 | 自建 key 索引覆盖 `os.Environ()`，重复 key 不叠加 |
| OpenAI 兼容请求 | JSON 请求体（`model`/`messages`/`tools`）序列化 |
| tool_calls 解析 | 假服务返回 `tool_calls[].function.arguments`，二次解析取 `command` |
| 观察消息回灌 | 头尾各 5000 字符截断，`elided_chars` 记录省略量 |
| 提交识别 | 首行为 `COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT` 且退出码 0 |
| 成本累计 | 读 `usage.prompt_tokens/completion_tokens` 按单价累加 |
| 重试 | 429 / 5xx 退避重试，401 直接失败 |
| `httptest` | 假 provider 起本地服务，`xgo test` 里驱动整个循环 |

### 3.3 Domain Text

```xgo
import "github.com/goplus/xgo/encoding/json"

tool := json`{"function": {"name": "bash"}}`!
echo tool.function.name   // bash
```

静态文本用 `!`（失败即 panic）。注意导入路径见 2.9。

## 4. 尚未验证

- SSE 流式响应（`text/event-stream` 逐行解析）——stdlib 能做，没写探针。
- `httptest` 之外的真实 provider 联调（需要 key）。
- 长输出截断的性能（10000 字符头尾切片无风险）。
- cobra Classfile 作为 heron 入口（受 2.4 限制，目前用普通 `.xgo`）。
- 真正的 SWE-bench 镜像（GB 级，含 conda/testbed）在 docker 里的全链路；目前用 busybox 验证了容器生命周期与状态持久化。
- yap / ydb / spx：本仓库用不到。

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

