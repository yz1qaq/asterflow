# AsterFlow 课程 · 01 平台骨架与会话快照

本目录是第 01 课的起点。在仓库根目录运行本课命令。用 `make study` 打开课程，切换分支后页面仍可阅读。

```sh
git switch course/01
git diff lesson-01-start..course/01
git switch codex/asterflow-final
```

课程源码按 Apache-2.0 移植自 [Q1mi/kbot 的 01-start 快照](https://github.com/Q1mi/kbot/tree/d23228664e2790a0d4b201205ff07dd50e4e5b8a/kbot-course)，调整了仓库根目录、Go 模块和学习入口。下面是快照配套的原课说明。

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

## 基础命令

```bash
make build
make test
make run
```
