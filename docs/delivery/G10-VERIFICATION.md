# G10 知识库本地验收

2026-12-11 在隔离环境运行当前工作区的 API、Worker、PostgreSQL/pgvector、Redis、Vite 管理端和桌面 Chrome。模型与 Embedding 端点使用本地 OpenAI 兼容协议替身，测试覆盖请求形状、返回值和缓存行为。外部供应商的可用性和真实语义质量另行评估。

| 场景 | 实际结果 |
| --- | --- |
| Markdown 同步 | 两篇文档通过 Asynq 投递到独立 Worker，均达到 processed。再次同步相同目录，投递 0 篇，跳过 2 篇。 |
| 查询与来源 | BM25、向量、混合三种检索都找到了退款片段，结果带 doc_id 和 chunk_id。 |
| 失败可查 | 添加空 Markdown 文件后，新增 1 条任务。文档标为 error，在任务 API 可查到 chunk 阶段和错误原因。 |
| 嵌入配置与缓存 | API 与 Worker 使用同一个 1536 维协议替身。重复检索 refund 时 API 进程只发起一次对应的 Embedding 请求。每个进程维护独立缓存，容量为 1024 条。 |
| SDK 试跑和发布 | 通过桌面表单注册别名 refund_lookup，绑定内置 search_knowledge_base。同空间试跑返回真实 PG 片段，另一空间的知识库试跑返回 404，成功版本可发布。 |
| 版本配置 | 在 Agent 页面选择模型、工具和知识库，数据库回读的版本快照保存了 kb_ids。追加版本表单回显上一版本所选的库。 |
| 模型与工具权限 | Eino 提供的 kb_id 枚举和默认值指向该版本的知识库；已有整批预检测试验证一项违规时整批零执行，下一合法批次可执行。 |
| 聊天和历史 | 从桌面发送退款问题，模型请求触发已发布工具，返回退款片段。刷新后仍能展开工具结果，API 历史中的调用版本、参数和片段来源匹配。 |

## 检索实现与参考边界

生产查询由 PostgreSQL 的全文排名和 pgvector 余弦距离各自召回，再用 RRF 合并，沿用固定 Final 的 PG 路径。参考源码中的额外词项重排位于内存检索器。按 ADR-0004，该内存路径作为契约对照；接入生产 PG 路径不需要再运行一次内存重排。

## 验证入口

- 后端运行 `go test -mod=readonly -race -count=1 ./internal/... ./cmd/...`。需要 PostgreSQL 的条件测试须显式设置隔离测试库地址。
- 管理端在 `web/admin` 运行 `npm run build` 和 `npm test`。本轮构建成功，9 个测试文件共 93 项通过。
- 桌面复验按根 README 的「知识库检索与 Agent 聊天」操作。生产发布、GitHub PR 和远程 CI 单独记录。

## 同一文档连续同步

使用独立 PostgreSQL、pgvector 和 Redis 连续同步旧版、新版 Markdown。修复前第二次投递发生任务 ID 冲突。修复后两份正文均可入队。回归测试让新版先完成，再执行并重试旧任务，确认检索分块仍是新版、旧任务标记为 superseded，未修改的文档再次同步会跳过。设置专用 pgvector 测试库地址 `ASTERFLOW_KB_TEST_DATABASE_URL`（与迁移测试库分开），以及 `ASTERFLOW_TEST_REDIS_URL` 后运行 `go test -race -count=1 ./internal/platform/kb`。
