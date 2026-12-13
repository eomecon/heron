# SWE-bench 批量跑分

```bash
# 拉取 Lite 前 5 条，在 docker 沙箱里跑，2 并发
export DEEPSEEK_API_KEY=...
heron bench -c config/swebench.yaml -subset lite -slice 0:5 -env docker -w 2 -out runs/lite
```

产物：

```
runs/lite/
├── preds.json                       # SWE-bench harness 直接读的预测
├── exit_statuses.json               # 每个结束状态的计数与实例列表
└── <instance_id>/
    └── <instance_id>.traj.json      # 单实例完整轨迹
```

`preds.json` 是累加写的：中途中断或分次跑，已完成的实例不会丢；重跑默认跳过已有预测，要重做加 `-redo-existing`。

数据集来源三种：`-subset lite`（Hugging Face datasets-server，无需 Python）、`-subset ./inst.jsonl`、`-subset ./inst.json`。实例字段（`instance_id`、`repo`、`base_commit`、`problem_statement` 等）可在配置模板里用 `{{field}}` 引用。

### 选实例

```bash
# 正则匹配 instance_id
heron bench -subset lite -filter '^django__'

# expr 表达式，可用全部数据集字段；字段名写错只是选不出实例，不报错
heron bench -subset lite -filter-expr 'repo contains "django"'

# 两个叠加：expr 先跑，正则再作用于剩下的
heron bench -subset lite -filter-expr 'repo contains "django"' -filter '^django__django-1'
```

### docker 沙箱

一实例一容器：`docker run -d` 起、每条命令 `docker exec`、实例结束删除。镜像名默认按 SWE-bench 约定从 instance id 推导（`__` → `_1776_`），数据集带 `image_name` 字段时以它为准。首次拉镜像较慢，`environment.pull_timeout` 默认 300 秒；`forward_env` 只转发宿主上确实存在的变量。`-env local` 在本机直接执行，只适合验证流程。

单元测试用假 `docker` 二进制只验证 argv；要碰真 daemon 用这个脚本，它检查容器能起、退出码透传、stderr 合并、跨 exec 的状态与文件修改保留、提交标记识别、cwd 生效、退出后容器被删除：

```bash
./scripts/verify-docker.sh              # busybox，约 4MB
./scripts/verify-docker.sh alpine:3.20  # 任意带 sh 的镜像
```
