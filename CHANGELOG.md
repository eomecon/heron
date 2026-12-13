# Changelog

<p align="right">
  <img alt="简体中文" src="https://img.shields.io/badge/%E7%AE%80%E4%BD%93%E4%B8%AD%E6%96%87-%E2%9C%93-2f81f7?style=flat-square">
  <a href="docs/en/CHANGELOG.md"><img alt="English" src="https://img.shields.io/badge/English-%E2%86%92-6e7781?style=flat-square"></a>
</p>

本文件记录对外可见的变更。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)。
版本号自 0.1.0 起是三段式 `MAJOR.MINOR.PATCH`，遵循 [SemVer](https://semver.org/lang/zh-CN/)。

## [0.1.0] - 2026-12-13

### 新增
- **CLI 与 Go 库双入口**：`cmd/heron` 是薄壳，核心是 `heron.Run(ctx, client, opts)` 一次调用跑完整个循环。
- **三种动作协议**：toolcall / text / responses，共用同一套限额、观察截断和轨迹格式。
- **SWE-bench 批量跑分**：`heron bench` 按 mini-swe-agent-1.1 格式落盘轨迹，上游 inspector 可直接打开。
- **轨迹格式**：每轮一条 bash 命令，执行后的输出原样回灌，直到提交或达到上限。

### 已知问题
- 模型每轮只能发一条命令，多命令任务需要多轮。
- 观察截断按字节数，不按语义。
