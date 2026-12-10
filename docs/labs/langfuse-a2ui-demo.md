# 用 Langfuse 跟踪人工审批

在完整发行分支的仓库根目录运行以下命令。Langfuse 扩展会启动其独立的 PostgreSQL、ClickHouse、Redis、对象存储、Web 和 Worker，首次拉取镜像和执行迁移需要一些时间。对外端口默认绑定回环地址，应用使用 18765，Langfuse 使用 3000，其对象存储使用 9090 和 9091。

~~~bash
make langfuse-preflight
make up-tracing
make demo
~~~

1. 从命令输出复制「人工审批 → Worker 恢复」一行的会话 ID。也可以登录 AsterFlow，打开「跨境电商运营平台」中的这条会话查看历史消息与卡片。
2. 打开 [本地 Langfuse](http://localhost:3000/)，使用 `admin@asterflow.local` 和 `admin12345` 登录。进入初始化的项目，在 Sessions 中使用命令输出的 `Langfuse Session ID` 查找执行记录。平台的会话 UUID 带连字符，导出器把它转成不带连字符的小写字符串，保证 API 与 Worker 的执行归到同一条 Session。OTLP 按批次导出，页面更新可能晚于会话完成。
3. 展开起始请求，核对 Agent、模型调用、只读工具，以及产生待审批记录的工具。调拨写操作需要操作人确认。定位恢复运行的记录，用同一会话 ID 对照 Worker 续跑的执行过程。
4. 在课程第 16、17、19 节分别查阅暂停、恢复和审计的实际 Go 代码。终端的 `make demo` 通过与浏览器相同的 A2UI action 批准模拟调拨。

如需自定义端口，启动前设置 `LANGFUSE_PORT`、`LANGFUSE_MINIO_PORT` 和 `LANGFUSE_MINIO_CONSOLE_PORT`。用 `make langfuse-ps` 查看服务状态，用 `make langfuse-logs` 查看日志。用 `make langfuse-down` 停止并保留数据。课堂配置会记录内容，使用自有业务数据时应按部署环境设置采样、内容采集和访问权限。
