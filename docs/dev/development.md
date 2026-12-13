# 开发

```bash
make build   # 编译到 ./heron
make test    # 单元测试
make check   # 提交前：fmt-check + vet + test + lint
```

`make lint` 要求 golangci-lint 与 `go.mod` 的 Go 版本一致，官方预编译包固定用旧 Go，装一次源码版：`make lint-install`。
