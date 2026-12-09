# AsterFlow 课程 · 04 身份与工作空间

本目录是第 04 课的起点。在仓库根目录运行本课命令。用 `make study` 打开课程，切换分支后页面仍可阅读。

```sh
git switch course/04
git diff lesson-04-start..course/04
git switch codex/asterflow-final
```

课程源码按 Apache-2.0 移植自 [Q1mi/kbot 的 04-start 快照](https://github.com/Q1mi/kbot/tree/088822c1446385e0d9ac9dc6d7978a13c591fc99/kbot-course)，调整了仓库根目录、Go 模块和学习入口。下面是快照配套的原课说明。

# kbot-course

## 课程资料

- [课程地图](docs/course-map.md)

本仓库保存《Go 企业级 AI Agent 平台实战》的逐课代码。

课程从最小 HTTP 服务开始，每一课使用两个标签：

```text
01-start → 01-end
02-start → 02-end
...
```

- `XX-start`：本课开始前可编译、可测试的代码；
- `XX-end`：完成本课核心实现并通过验收的代码。

## 当前起点

`01-start` 只提供：

- Go Module；
- 最小 Makefile；
- `/healthz`；
- SIGINT/SIGTERM 与优雅退出。

第 01 课结束后，项目将增加：

- `internal/domain`：最小领域对象；
- `internal/platform`：控制面入口；
- `internal/runtime/engine`：Runtime 稳定接口；
- Conversation 固定 AgentVersion 的自动化测试。

## 基础命令

```bash
make build
make test
make run
```

## Admin Console

`web/admin` 从第 04 课开始直接提供最终 React Admin 源码。前端用于调用 API、查看会话、审批、评测和 Trace，课程现场编码聚焦 Go Agent 后端。
