# G08 沙箱 Runner 验收

- **任务**　ENG-019，FR-04 五源工具及沙箱中的 `code_execution`。固定 Final 对照独立 Runner、HTTP 调用、受限 Docker 容器和启动回收。
- **主要路径**　Server 持有 Runner HTTP Client，独立 Runner 持有 Docker CLI 执行后端。注册工具版本固定脚本语言，试跑和 Eino 调用复用同一 Registry 与参数校验。平台就绪检查覆盖 PostgreSQL、Redis 和 Runner。
- **启动回收**　Docker 容器带稳定 Runner ID 标签。真实 Docker 验收创建了各归两个 Runner ID 的测试容器，启动收回当前 Runner 的容器，保留另一 ID 的容器。标签仅适用于新建容器。同一 Docker daemon 上每个 Runner 的 ID 应唯一且重启后保持一致。
- **桌面 Chrome**　独立 PostgreSQL、Redis 和实际 Runner 上验证 REST 回归、Python 输出 42、发布 Python v1、Shell v2 成功及脚本失败、Viewer 只读。通过隔离 OpenAI 兼容夹具触发 Agent 工具调用，夹具收到实际 Docker 返回的 42，刷新聊天页可再次读到工具记录与结果。
- **本地门禁**　全量 Go race 使用隔离 PostgreSQL、Redis 和本机 Docker 专项开关，Go vet、构建和依赖检查通过。管理端 89 个测试、生产构建和文档检查通过。模型使用本地夹具。
- **本地启动**　分别运行 `make up` 与 `make sandbox-runner`，详见 [README](../../README.md)。本组无数据库迁移。
- **后续**　PR、远程 CI 与合并待办。G09 接入 MCP / A2A，G16 补沙箱审计持久化，G22 补完整镜像与 Compose。

[交付路线图](ROADMAP.md)
