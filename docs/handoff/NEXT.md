# G10 知识库

**2026-12-11 · G10**　题设范围已在工作区完成本地验收，见 [G10 验收记录](../delivery/G10-VERIFICATION.md)。API/Worker 嵌入配置与缓存、模型可见的 kb_id、SDK 试跑与发布、Agent 绑定及桌面聊天回读均已接入。下一组是 G11 Skills。G08、G09、G10 分组提交评审。

**2026-12-10 · G10 / ENG-022**　[知识库和来源迁移](next/G10-kb-sources.md)已布置。000014 已保存，上下迁移已通过隔离 PostgreSQL 验证。[000015 文档与摄取任务](next/G10-kb-documents-jobs.md)已保存并通过隔离库迁移验证。[000016 文档分块与检索索引](next/G10-kb-chunks.md)已保存并通过隔离库上下迁移。[知识库创建和读取查询](next/G10-kb-queries.md)已保存，正式 sqlc 包编译通过。[知识库领域对象和 Store](next/G10-kb-store.md)已保存，包编译通过。[创建与列表 Service](next/G10-kb-service.md)与必要参数校验已保存。[Gin Handler 与错误响应](next/G10-kb-handler.md)已保存。[HTTP 路由与启动装配](next/G10-kb-routes.md)已保存。React 管理端 /kbs 已接入创建和当前空间列表；桌面 Chrome 对接本次源码构建的 Go 服务、独立 PG/Redis，验证创建 201、刷新回读、空间切换、空白名称及 viewer 只读。前端构建和 93 项既有测试通过。[Markdown 来源类型、SQL 和生成代码](next/G10-kb-connector-queries.md)已保存。[来源配置 Store](next/G10-kb-connector-store.md)已保存并通过隔离 PG 服务验证。[Markdown 来源配置服务](next/G10-kb-connector-service.md)已保存。[来源列表 HTTP](next/G10-kb-connector-http.md)已保存。桌面端 /kbs/:kbID 可查看资料来源，Markdown 配置显示 root_path。已用当前 Go 服务和临时 PG/Redis 在桌面 Chrome 验证空列表、预置来源刷新回读、跨空间旧链接和 viewer 查看。构建与 93 项既有前端测试通过。[Markdown 文件夹枚举和哈希](next/G10-markdown-list.md)已保存。[打开 Markdown 来源文档](next/G10-markdown-fetch.md)已保存并编译。[同步时读取单篇正文](next/G10-read-document.md)已保存，相关包已编译。[稳定文档 ID](next/G10-stable-document-id.md)已保存，知识库包编译通过。[文档查询与更新](next/G10-document-queries.md)已保存并生成三个方法。[查询旧文档记录](next/G10-get-document-store.md)已保存。[保存文档记录](next/G10-upsert-document-store.md)已保存。[查询知识库文档列表](next/G10-list-documents-store.md)已保存。[文档列表 HTTP 入口](next/G10-list-documents-http.md)已保存。详情页新增「文档」标签，与「资料来源」并列。当前 Go 服务和临时 PostgreSQL/Redis 已在桌面 Chrome 验证空列表、预置 pending/processed 记录刷新、viewer 读取、跨空间旧链接及模拟错误后的恢复。管理端构建和既有 93 项测试通过；预置文档不计为摄取链路验收。[摄取任务 SQL](next/G10-ingest-job-queries.md)已保存并生成。[摄取任务写入 Store](next/G10-ingest-job-store-write.md)已保存。[摄取任务列表](next/G10-ingest-job-list.md)已保存。[任务列表 HTTP 入口](next/G10-ingest-jobs-http.md)已保存。桌面详情页已接「摄取任务」标签；临时 PostgreSQL 预置同文档两次记录，当前 Go API 与 Chrome 验证空列表、阶段、错误、完成时间、计数、刷新、模拟查询失败恢复、viewer 读取与跨空间 404。前端构建及 93 项既有测试通过。[摄取正文切分](next/G10-ingest-chunk-text.md)已保存并编译。[嵌入接口与本地分词](next/G10-embedder-tokenize.md)已保存。[本地向量化](next/G10-local-embedder.md)已保存。[Eino OpenAI 嵌入器](next/G10-openai-embedder.md)已保存，可编译；go.mod 尚标注 ACL 为 indirect。[检索器公共契约](next/G10-retriever-index-contract.md)已保存。[片段索引 SQL](next/G10-pgvector-index-sql.md)已保存并生成。[Go 索引事务](next/G10-pgvector-index-go.md)已保存。[混合检索](next/G10-hybrid-search.md)已保存并编译。[任务阶段和文档状态](next/G10-ingest-mark-document.md)已保存。[单篇文档摄取](next/G10-ingest-document.md)已保存，kb、retriever 已编译，cmd/server 测试通过。[Asynq 摄取任务](next/G10-ingest-asynq-task.md)已保存。[摄取队列客户端与装配](next/G10-ingest-enqueuer.md)已保存。[目录增量同步与投递](next/G10-sync-connector.md)已保存。[Markdown 允许目录检查](next/G10-markdown-allowed-roots.md)已保存。[允许目录启动配置](next/G10-markdown-roots-startup.md)已保存，.env.example 已补配置示例。[Markdown 同步 HTTP 接口](next/G10-markdown-sync-http.md)已保存。桌面「资料来源」已接同步目录表单；独立 PG、Redis 和真实 Gin/Vite/Chrome 验证空输入、不存在目录后恢复、扫描 2 篇投递 1 篇跳过 1 篇、文档 pending 持久化及 viewer 只读。跳过场景预置一条同哈希 processed 记录。构建与 93 项前端测试通过。[独立摄取 worker](next/G10-kb-ingest-worker.md)及 make worker 已保存；worker 可编译，上一节已在临时副本验证真实消费。[关键词与向量检索 SQL](next/G10-search-mode-queries.md)已保存并生成。[Go 检索模式分派](next/G10-retriever-search-mode.md)已保存。[知识库检索 HTTP](next/G10-kb-search-http.md)已保存。桌面详情页已接「检索对比」，一次并行发送三种模式的请求，显示排名、得分、片段和来源。已用实际 API、worker、临时 PG/Redis 与桌面 Chrome 验证 refund 返回 1/2/2 条、来源展开、空命中、模拟向量一路失败与重试、member 检索及权限降为 viewer 后移除入口。构建和既有 93 项前端测试通过。

**2026-12-10 · G09 A2A**　G09 两个子任务均已本地验收。接下来按 G10 的 ENG-022 学习知识库来源、文档与异步摄取。 [验收记录](../delivery/ENG-021-VERIFICATION.md)

**2026-12-10 · G09 MCP**　ENG-020 已完成本地验收。 [验收记录](../delivery/ENG-020-VERIFICATION.md)

G08 已完成本地验收。Server 通过 HTTP 调独立 Runner，Runner 用受限 Docker 容器执行 Python/Shell。平台就绪检查覆盖 PostgreSQL、Redis、Runner。工具管理端可创建、试跑、发布代码工具。固定版本已通过 Agent 聊天，并在刷新后显示保存的工具结果。启动回收按稳定 Runner ID 筛选。证据见 [G08 验收记录](../delivery/G08-VERIFICATION.md)。

完整镜像与 Compose 在 G22，沙箱审计持久化在 G16。


## G07 工具闭环交付记录

G06 初版和[补充 PR #18](https://github.com/yz1qaq/asterflow/pull/18) 均已合并。进入 G07 时先在固定版 Final 的独立环境演示对应功能，再核对实现路径，由学员编写 2–3 个紧密相关的 Go/SQL 改动。助手维护 React、验证、文档和评审。新增代码的调用关系和输入输出在对话中直接讲解。见[路线图](../delivery/ROADMAP.md)。

1. 工具注册、列表和版本查询已通过隔离 PostgreSQL race 与桌面浏览器验收。[追加版本的 SQL、Store 与装配](next/G07-tool-version-storage.md)已保存，隔离 PostgreSQL race 确认同一工具并发得到连续的 v2–v9。[追加版本的 Service 和 Gin](next/G07-tool-version-http.md)已保存并通过隔离 PostgreSQL HTTP race，React 的「新建版本」已通过桌面浏览器验收。[试跑记录的迁移、查询与领域类型](next/G07-tool-test-runs.md)已保存，隔离 PostgreSQL race 和回退测试通过。[试跑记录 Store 与 Service](next/G07-tool-test-store.md)已保存，正式隔离 PostgreSQL race 验证指定版本归属。[执行前加载工具版本配置](next/G07-tool-execution-config.md)已保存，隔离 PostgreSQL race 通过。[REST 执行器与受控 HTTP 客户端](next/G07-rest-executor.md)已保存并通过隔离 Crossborder 实测。[参数校验和 Runtime Registry](next/G07-tool-registry-runtime.md)已保存，正式隔离电商回归通过。[试跑 HTTP API](next/G07-tool-test-http.md)已保存，正式 HTTP race 与桌面 React 试跑通过。隔离 Crossborder 与 PostgreSQL 回读证明成功和失败按实际版本保存。[发布指定工具版本](next/G07-tool-publish.md)已保存，隔离 PostgreSQL HTTP race 与桌面 React 联调通过。[Agent 快照绑定已发布工具版本](next/G07-agent-tool-binding.md)已保存，React 新建和追加版本已接工具选择，桌面隔离联调验证新旧快照分别固定 v2 / v1。`writeAgentError` 已映射跨空间工具为 404，正式隔离 PostgreSQL HTTP race 通过。试跑记录使用开始执行时选定的 VersionID，发布按目标版本查成功结果。后续布置代码时在对话里直接贴出全部需要新增或替换的代码。
2. [会话把固定工具版本传给 Engine](next/G07-conversation-tool-versions.md)已保存、正式隔离 PostgreSQL race 通过。[按固定版本构造 Eino 工具](next/G07-tool-build-by-version.md)已保存并通过正式隔离 PostgreSQL、ToolsNode 和本地双端点验收。[Engine 组装工具列表](next/G07-engine-build-tools.md)已保存，正式 ToolsNode race 通过。[Eino OpenAI 模型适配器](next/G07-eino-model-provider.md)已保存并通过正式 race。[ADK 执行固定版本工具](next/G07-adk-tool-loop.md)已保存并通过正式 Engine race。[实时工具事件](next/G07-live-tool-events.md)已保存并通过正式 Engine race。[工具消息入库与跨轮回放](next/G07-persist-tool-history.md)已保存并在正式工作区通过隔离 PG race，React 历史工具详情已接通。
3. 第 4 天学习验收通过。正式工作区使用隔离 PostgreSQL 与桌面 Chrome，验证了同一轮订单和库存查询、工具事件配对、跨轮回放与刷新。Crossborder 模块名已统一，本地门禁通过。G07 已保存[追加版本的冲突保护](next/G07-tool-version-conflict.md)，正式隔离 PostgreSQL 回归验证旧配置无法在凭据清空后重新落库。[未知工具的失败轨迹](next/G07-unknown-tool-fallback.md)已写入正式工作区，Engine、会话、HTTP race 和隔离桌面回读通过。[正常工具调用的主记录 ID](next/G07-tool-call-identity.md)已写入正式工作区并合入回归。本地门禁与桌面回读通过。[PR #19](https://github.com/yz1qaq/asterflow/pull/19) 在 `7c35422` 的远程 CI 全绿。提交复审发现工具端点查询凭据回显与 Eino 显式零值丢失。[端点配置回显修复](next/G07-endpoint-config-privacy.md)已按授权写入正式工作区，通过本地门禁和隔离桌面复验。Eino 零值修复已按授权保存，同步与流式回归、隔离本地门禁和桌面工具链路均已通过。修复提交 `8ea9b6a` 的远程 CI 与 Eino 零值复审已通过。[端点重复字段与试跑错误](next/G07-tool-endpoint-review.md)已写入正式 Go 工作区和既有回归测试。隔离 PostgreSQL/Redis 上的 make check 与桌面 Chrome 通过。PR #19 的 `2397190` 通过远程 CI、针对性隔离 PostgreSQL race 和独立静态复审，PR #19 已合并为 `a195f3d`。见[G07 验收](../delivery/G07-VERIFICATION.md)。

## Final 能力延后归属（防遗漏）

| Final 能力 | 现状 | 落到 |
| --- | --- | --- |
| Agent 快照工具/技能/知识库引用 | 工具快照已接表单、ADK 与会话；技能、知识库待实现 | G07/G10/G11 |
| agent_endpoints | 未建表 | G09 |
| teams | 未建表 | G13 |
| skill_triggers | 未建表 | G11 |
| checkpoints | 未建表 | G12 |
| conversation_runtime_configs 独立表 | 暂用 conversations.runtime_config_json | 已固化版本；必要时再迁移 |
| model_call_logs / OTel | 未建 | G17 |
| 额度预留 | 仅 ErrQuotaExceeded | G15 |
| 审批/A2UI | 聊天仅完成/失败/取消 | G12 |
| WebSocket | G06 事件流目前只有 SSE 接入 | G19 接入身份/Origin/断连，G20 核对协议一致性 |
| mockllm / CLI / SDK / 部署 | 未做 | G20/G21/G22 |
| prompt_usage_logs | 未建 | G16 审计事实与查询；G17 验证可观测性关联 |

每组验收必须逐项标注“已实现”或“归到 Gxx”，G22 汇总核对。
