# ENG-020 MCP 工具

## 本机试跑

在项目根目录运行 `go run ./testdata/mcp-order`。示例仅监听回环地址。使用本机原生方式运行平台时，在开发环境的 `ASTERFLOW_TOOL_ALLOWED_HOSTS` 列表中加入 `127.0.0.1`，启动或重启 `make up`。

在工具管理页注册 `get_order_mcp`，来源选 MCP，鉴权留空。端点配置和参数 Schema 分别填写以下 JSON。

```json
{"url":"http://127.0.0.1:8092/mcp","transport":"streamable_http","tool_name":"get_order"}
```

```json
{"type":"object","properties":{"order_id":{"type":"string"}},"required":["order_id"]}
```

试跑输入 `{"order_id":"MCP-1001"}` 返回「订单 MCP-1001 已发货」。空对象会在本地参数校验阶段被拒绝。使用其他订单号会收到远端工具错误。成功后发布该版本，把工具绑定到带模型配置的 Agent，创建新会话并查询订单。

## 本地验收记录

- 桌面 Chrome 通过真实平台 API 创建工具并试跑。随后通过相同登录会话发布、绑定工具、创建会话并发送聊天请求。模型使用本地 OpenAI 协议替身，分别生成工具请求、读取工具结果并生成回答。MCP 服务运行真实的 Streamable HTTP 协议，订单数据为固定样例。
- 使用隔离 PostgreSQL 从会话详情回读工具参数、结果、固定版本 ID 和 tool 消息。打开聊天页并刷新后仍显示最终答复。
- JSON 与 SSE、鉴权、会话关闭、调用取消、远端断连和受控 stdio 子进程运行与回收均有协议回归。App 的可注册端点使用 HTTP。stdio 只在可信测试进程中使用。
- 固定版本的 mcp-go 在主动关闭时自行构造 DELETE 请求。执行器为发往当前端点的关闭请求附加当前工具版本的鉴权头；连接池和重定向策略沿用 Registry 配置。
- 正式代码通过带隔离 PG 的根模块 Go race 回归、93 项管理端测试与生产构建。
