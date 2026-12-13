# heron — 开发任务
#
# 所有目标都在仓库根目录执行。

GO      ?= go
BIN     ?= heron
PKG     ?= ./...

# golangci-lint 必须用与 go.mod 相同的 Go 版本构建，否则拒绝加载配置
# （报 "the Go language version used to build golangci-lint is lower than
# the targeted Go version"）。官方预编译包固定用旧 Go，装一次源码版：
GOLANGCI_VERSION ?= v2.15.0
GOLANGCI         ?= golangci-lint

.PHONY: all build test vet fmt fmt-check lint lint-install check clean

all: check

## build: 编译二进制到 ./heron
build:
	$(GO) build -o $(BIN) ./cmd/heron

## test: 跑全部单元测试
test:
	$(GO) test $(PKG)

## vet: go vet 全量检查
vet:
	$(GO) vet -all $(PKG)

## fmt: 格式化（gofmt + gofmt -s）
fmt:
	gofmt -s -w .

## fmt-check: 检查格式，不修改
fmt-check:
	@out=$$(gofmt -s -l .); \
	if [ -n "$$out" ]; then \
		echo "gofmt needed:"; echo "$$out"; exit 1; \
	fi

## lint: golangci-lint
lint:
	$(GOLANGCI) run $(PKG)

## lint-install: 用当前 Go 版本重建 golangci-lint（版本不匹配时跑这个）
lint-install:
	GOFLAGS=-mod=mod $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	@echo "installed to $$(go env GOPATH)/bin — make sure it precedes any older copy on PATH"

## check: 提交前跑一遍
check: fmt-check vet test lint

## clean: 清理构建产物
clean:
	rm -f $(BIN)
	rm -rf runs/

readme:
	python3 scripts/readme.py
