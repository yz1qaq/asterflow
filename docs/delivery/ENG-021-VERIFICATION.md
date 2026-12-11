# ENG-021 远端 Agent 工具

AsterFlow 按固定 Final 的 A2A v1.0.1 JSON-RPC 约定，将远端 Agent 注册成可版本化的工具。每次执行先读取 Agent Card，按顺序选择第一个声明了 URL 的 JSONRPC 接口，再调用 SendMessage。卡片和选中接口必须同源。版本的鉴权头用于两次请求。接口声明的 tenant 进入参数，protocolVersion 进入 A2A-Version 请求头。

## 桌面试跑

在项目根目录启动本地物流 Agent。

```bash
go run ./testdata/a2a-logistics
```

在本机开发环境的 ASTERFLOW_TOOL_ALLOWED_HOSTS 列表中加入 127.0.0.1，再执行 make up。进入工作空间的工具管理页，注册工具 ask_logistics，来源选 A2A，Agent Card 地址填写 `http://127.0.0.1:8093/.well-known/agent-card.json`。示例使用以下参数 Schema，鉴权留空。

```json
{"type":"object","properties":{"message":{"type":"string"}},"required":["message"]}
```

用 `{"message":"查询 A2A-1001 的物流"}` 试跑。执行器补齐 messageId，将文本放入 ROLE_USER 消息的 parts。物流 Agent 通过 ROLE_AGENT 消息返回「订单 A2A-1001 已发货」。试跑结果保留远端 JSON-RPC result 的完整结构。使用自定义 Schema 时，也可以直接传包含 parts、taskId 的完整 message 以及 configuration 和 metadata。

试跑成功后发布工具版本，将工具绑定到已配置模型的 Agent，再创建新会话查询 A2A-1001。工具调用记录会关联该次执行的工具版本。

## 本地验收

- 桌面 Chrome 在真实平台 API 创建工作空间和 A2A 工具，读取卡片、执行试跑并显示物流回复。随后通过相同登录会话发布该版本、绑定 Agent 并发送聊天请求。刷新聊天页后可见最终回答。通过会话详情接口从隔离 PostgreSQL 回读版本 ID、调用参数、结果以及 tool 消息。
- 本地模型替身生成可重复的工具调用与最终回答。远端物流 Agent 是使用固定订单的独立 HTTP 进程，两端经 JSON-RPC 通信。
- 协议回归覆盖单条文本与完整消息、接口优先级、兼容 url 字段、请求头和 tenant、非同源接口、缺少 JSONRPC 接口、远端错误、错误响应 ID、缺失结果以及运行中取消。追加版本沿用凭据的 PostgreSQL 回归也涵盖 A2A。
- 固定 Final 的交付方法是 SendMessage。流式调用、异步任务查询、订阅、推送与 Agent Card 签名验证属于该版本范围以外的能力。

根模块 Go 测试启用 race 并连接隔离 PostgreSQL。首次并行运行时，已有长会话续租测试在读取历史时遇到 context canceled；改用两个包并行后全量通过。93 项前端测试、生产构建、Go vet、依赖一致性与文档检查通过。
