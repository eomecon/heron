# 作为 Go 库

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
