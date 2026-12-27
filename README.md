# AsterFlow · 星流

**企业级 Agent 编排与治理平台。**

AsterFlow 将模型、提示词、技能、工具、知识库与多Agent编排纳入版本化控制面，为业务提供可追踪、可审批、可评估的Agent执行能力。

## 项目状态

需求与基础工程、G01登录用户管理和G02空间/成员治理已合并。G02最终head的Documentation/Go/Web CI与AI复审通过，已接通真实PG、Gin权限及React空间/成员/当前空间选择。G03 模型配置已由 [PR #14](https://github.com/yz1qaq/asterflow/pull/14) 合并，包含供应商账户、部署计价、方案版本与环境绑定。G04 提示词治理和 G05 Agent / 会话管理已合并。G06 初版聊天由 [PR #17](https://github.com/yz1qaq/asterflow/pull/17) 合并，ADK、续租及管理功能由[补充 PR #18](https://github.com/yz1qaq/asterflow/pull/18) 合并。G07 工具管理和会话工具调用已通过本地验收。详见[交付状态](docs/delivery/STATUS.md)。尚无生产部署。

目标范围包括：身份与空间权限、模型管理、Prompt治理、五源工具、Skills、知识检索、Agent/Team、审批与A2UI、Guard、Eval、审计观测、外部渠道、SDK/CLI、独立业务场景及部署。

## 文档导航

| 文档 | 用途 |
| --- | --- |
| [产品需求](docs/product/PRD.md) | 用户、场景、功能与验收 |
| [架构设计](docs/architecture/ARCHITECTURE.md) | 系统边界、分层、运行与部署 |
| [模块职责](docs/architecture/MODULES.md) | 模块依赖、责任和交付边界 |
| [数据模型](docs/architecture/DATA-MODEL.md) | 实体、版本、事务和租约 |
| [接口约定](docs/architecture/API-CONVENTIONS.md) | HTTP、事件、错误和权限 |
| [迭代Backlog](docs/delivery/BACKLOG.md) | Epic、任务顺序与验收 |
| [需求组合并计划](docs/delivery/ROADMAP.md) | ENG-001至038，后续22组、同组集中交付 |
| [协作规范](CONTRIBUTING.md) | 分支、提交、PR与合并 |
| [代码评审](docs/process/CODE-REVIEW.md) | 评审维度、问题分级和复审 |
| [完成标准](docs/process/DEFINITION-OF-DONE.md) | 交付必须具备的证据 |
| [首项工程任务](docs/tasks/ENG-001.md) | 配置与HTTP基础服务任务 |
| [需求追踪](docs/reference/TRACEABILITY.md) | 需求到模块、任务和证据的映射 |
| [架构决策](docs/architecture/adr/0001-reference-and-boundaries.md) | 技术基线与设计取舍 |

## 文档检查

Python 3.9+，无需第三方依赖：

```bash
python3 scripts/check_repo.py
python3 -m unittest discover -s scripts -p 'test_*.py' -v
git diff --check
```

当前管理端支持登录、空间与成员、模型配置、Prompt 治理、Agent 版本、会话聊天、工具版本管理和试跑。

## 后端启动与检查

本机需要make、Python3.9+及可用Go。Makefile以命令级固定Go1.26.6，不修改全局环境。当前要求ASTERFLOW_DATABASE_URL、ASTERFLOW_REDIS_URL，以及各自至少32字节的ASTERFLOW_JWT_SECRET_KEY和ASTERFLOW_CREDENTIAL_SECRET_KEY。平台与 Runner 另共用一枚至少 32 字节且不含空白的 ASTERFLOW_SANDBOX_RUNNER_TOKEN。先按下方本地PG说明准备可信的.env。

一条命令完成编译、启动PG/Redis、应用迁移并同时启动后端与前端：

```bash
make up
```

另开一个终端在仓库根目录启动独立 Runner。两个命令都会加载 `.env`。新建本地环境时，可用 `openssl rand -hex 32` 生成 Runner Token 并填入 `.env`。

```bash
make sandbox-runner
```

Runner 需要可用的 Docker daemon，默认监听 `127.0.0.1:8081`。它会在开始监听前按归属标签清理残留容器，并检查 Python、Shell 镜像。共享 Docker daemon 时给每个 Runner 配置不同且重启时不变的 `ASTERFLOW_SANDBOX_RUNNER_ID`。管理端在 [127.0.0.1:15174](http://127.0.0.1:15174/)。

分开启动平台与依赖时运行：

```bash
make db-up
make migrate-up
make run
```

默认监听:18090，另开终端：

```bash
curl -i http://127.0.0.1:18090/healthz
curl -i http://127.0.0.1:18090/readyz
```

API 存活时 `/healthz` 返回 200。 `/readyz` 在两秒内依次检查 PostgreSQL、Redis 和 Runner，全部正常时返回 200，任何依赖不可用时返回 503。两个终端分别用 Ctrl+C 停止。

```bash
ASTERFLOW_HTTP_ADDR=127.0.0.1:18091 GIN_MODE=release make run
make check
make build
./bin/asterflow
```

首次先make web-install安装前端锁定依赖；make check执行文档、Go依赖一致性、race/vet/build及前端测试/类型检查/构建；build生成的bin目录已忽略。HTTP地址未设置时用默认，显式空白或非法host:port/端口1–65535以错误退出。数据库URL必需，启动连接失败退出1；Redis启动时Ping失败同样退出1（Prompt缓存跨进程失效依赖它）。运行期间用 `/readyz` 检查依赖状态。

## 业务工具调用

工具管理接口保存版本、校验 Schema 与端点配置，指定版本试跑成功后可发布。新版本的端点配置禁止同名地址字段，URL 不接受查询参数或片段。历史配置不符合显示规则时，版本详情会隐藏端点，执行仍使用已保存的配置。鉴权凭据通过独立配置加密保存。Agent 版本快照引用具体工具版本。会话执行时，Eino ADK 把工具结果交给模型，Gin 把实时事件交给网页，会话服务把完整消息和工具调用记录写入平台库。

```mermaid
flowchart LR
    Web["React 管理端"] --> API["Gin · 认证与空间权限"]
    API --> Tools["工具 Service · 版本、试跑、发布"]
    Tools --> PlatformDB[("平台 PostgreSQL")]
    API --> Turn["会话 RunTurn · 读取快照与租约"]
    Turn --> Engine["Executor · Eino ADK"]
    Engine --> Model["模型 Gateway"]
    Engine --> Registry["Registry · 按版本构建工具"]
    Registry --> Tools
    Registry --> Validate["Schema 校验"]
    Validate --> SDK["internal SDK"]
    Validate --> Code["code_execution · 沙箱执行器"]
    Code -->|HTTP| Runner["独立 Sandbox Runner"]
    Runner --> Docker["受限 Docker 容器 · Python / Shell"]
    Validate --> A2A["A2A 执行器"]
    A2A -->|获取 Agent Card| Card["远端 Agent"]
    A2A -->|JSON-RPC SendMessage| Card
    Validate --> MCP["MCP 执行器 · Eino 工具适配器"]
    MCP -->|Streamable HTTP| Remote["远端 MCP 服务"]
    Validate --> REST["REST 执行器 · 端点校验与请求"]
    REST --> Business["独立 Crossborder HTTP"]
    Business --> BusinessDB[("业务 PostgreSQL")]
    Engine --> Turn
    Turn -->|CommitTurn · 消息和调用记录| PlatformDB
    Turn -->|SSE · 工具事件和回答| Web
```

见[独立业务启动说明](crossborder/README.md)、[G07 验收记录](docs/delivery/G07-VERIFICATION.md)和[G08 验收记录](docs/delivery/G08-VERIFICATION.md)。

本地可用固定订单验证 MCP 管理端试跑和 Agent 聊天。[MCP 示例与验收](docs/delivery/ENG-020-VERIFICATION.md)

本地物流 Agent 提供 A2A 卡片和 SendMessage 接口，可从管理端试跑、发布并绑定到聊天 Agent。[A2A 示例与验收](docs/delivery/ENG-021-VERIFICATION.md)

## 当前启动与退出路径

```mermaid
flowchart TD
    A[main] --> B[start: 配置 / 信号ctx]
    B --> C[postgres.Open: 5秒检查]
    C -->|失败| X[错误返回 / 退出1]
    C -->|成功| D[NewRouter: 注入 PG / Redis / Runner 探针]
    D --> E[run: HTTP监听 / Serve]
    E --> H[healthz: 存活200]
    E --> R[readyz: 三项探针 / 2秒总超时]
    R -->|正常| OK[200 ok]
    R -->|失败| NO[503 not ready]
    SIG[SIGINT / SIGTERM] --> F[ctx取消]
    F --> G[Shutdown最多5秒 / 超时Close]
    G --> I[等待run返回]
    I --> P[pool.Close]
    P --> S[stop信号监听 / 返回main]
```

[本地验收记录](docs/delivery/ENG-002-VERIFICATION.md)列明已运行和待执行范围。该ENG-002切片不含业务表/迁移/认证/模型/Agent；当前迁移增量另见ENG-003，不能代替完整产品验收。

## 本地PostgreSQL

Docker需运行。首次复制.env.example到.env并替换开发密码，确保两个URL中的密码与ASTERFLOW_POSTGRES_PASSWORD一致；由助手准备的本地环境已生成忽略文件.env，不要覆盖它。真实凭据不可提交。

```bash
make db-up
make db-status
set -a
source .env
set +a
make test-postgres
```

Go不自动读取.env；source是当前终端显式加载本机可信配置。test-postgres只读检查连接；新增迁移测试在临时schema执行DDL并清理，见下方数据库迁移说明。test-postgres要求显式测试URL；普通go test没有该变量时会跳过真实PG测试。
默认只绑定127.0.0.1:25432，Compose项目asterflow使用独立容器和数据卷；`make db-up` 同时启动 Redis（默认127.0.0.1:25433，仅Pub/Sub、无持久化）。镜像固定为官方PG16/pgvector多架构索引digest，支持AMD64/ARM64，本机已验证PG16.16；CI使用同一索引，ENG-002远程已通过；当前分支新增迁移用例的远程结果待推送确认。数据未与旧项目共享。

```bash
make db-stop
make db-up
make db-down
```

stop停止数据库，up恢复启动；down移除本项目容器和网络并保留数据卷。修改.env密码不会修改已有数据卷中的角色密码。主程序已装配Open，先连接PG再启动HTTP；healthz不探测数据库，readyz实时检查。PG恢复后可重新就绪，无须重启Go服务。
任务范围见[ENG-002](docs/tasks/ENG-002.md)，真实故障与集中检查证据见[验收记录](docs/delivery/ENG-002-VERIFICATION.md)。

## 数据库迁移

ENG-003迁移CLI和初始IAM七表SQL已完成本地验收，query解析缺陷已修复；ENG-003验收时开发库为version=1 dirty=false；2026-11-16已通过G02隔离验证并应用000002，G03已应用000003至000005，G03 验收时实查 version=5 dirty=false，环境绑定表和约束已确认存在，详见[迁移验收](docs/delivery/ENG-003-VERIFICATION.md)。

2026-11-24 只读核对开发库为 version=11、dirty=false。

新环境在已导出.env的终端执行；已有数据库重复up会正常无变更：

```bash
make migrate-up
make migrate-version
```

迁移由独立cmd/migrate命令管理；HTTP服务启动只连接PG，不自动修改表结构。版本000001包含七张表，schema_migrations记录当前版本及dirty。初始表存在不代表用户登录或权限接口已实现。

make migrate-down回退一版，具体影响以down脚本为准：000005删除环境绑定及其限额配置，000004删除Profile/版本表，000003删除账户/部署表及配置，000002移除角色约束和索引，000001会删除七表及数据；自动回退验收仅在临时schema中执行。完整命令、失败处理与部署目录要求见[迁移操作说明](docs/operations/DATABASE-MIGRATIONS.md)。


## 用户登录与管理端

在后端启动后，另开终端：

```bash
make web-install
make web-dev
```

打开[管理端](http://127.0.0.1:15174/)。前端代理/healthz、/readyz、/api到18090，保留旧项目15173端口。
管理员初始化默认关闭；本机忽略的.env已显式开启并准备随机凭据，可在本机查看ASTERFLOW_AUTOSEED_ADMIN_EMAIL/PASSWORD。生产和新环境必须显式提供配置，不提供公开固定密码。已有管理员重启后保留原密码。
普通用户可登录，创建/查询用户仅全局管理员可用。创建用户成功201，重复邮箱409，缺身份401，权限不足403。

```bash
make web-check
ASTERFLOW_WEB_PORT=15176 ASTERFLOW_DEV_API_TARGET=http://127.0.0.1:18092 make web-dev
```

前后端分别在各自终端Ctrl+C停止，重新执行原命令启动。改后端端口时同步设置前端代理目标。
前端部署静态托管将在后续SDK/部署需求组接入，当前通过独立Vite开发进程访问。

```mermaid
flowchart LR
    UI["React 登录 / 用户 / 空间 / 成员页"] --> Client["Axios：Bearer / X-Workspace-ID"]
    Client --> Proxy[Vite 开发代理]
    Proxy --> Gin[Gin 路由]
    Gin --> Login[公开 Login Handler]
    Gin --> Auth["Auth：JWT / 最新用户"]
    Auth --> SpaceHandler[空间与成员 Handler]
    Auth --> Workspace["Workspace：空间存在性 / 角色 / 操作"]
    Workspace --> ContextHandler[当前空间 Context Handler]
    Auth --> Admin[RequireGlobalAdmin]
    Admin --> UserHandler[创建用户 / 用户列表 Handler]
    Login --> Service["IAM Service：用户 / 空间 / 成员权限"]
    UserHandler --> Service
    SpaceHandler --> Service
    Auth --> Service
    Workspace --> Service
    Service --> Store["PostgresStore：事务 / 空间行锁"]
    Store --> Queries[sqlc Queries]
    Queries --> PG[(PostgreSQL)]
```

[管理端说明](web/admin/README.md)和[G01验收记录](docs/delivery/G01-VERIFICATION.md)区分测试夹具、真实PG、桌面浏览器与远程Checks。


## 模型配置的当前调用链

```mermaid
flowchart LR
    Page["React 账户 / 部署 / 方案版本 / 环境绑定"] --> Client["Axios：Bearer / 显式空间Header"]
    Client --> Auth["Gin Auth"]
    Auth --> Workspace["Workspace：角色与操作权限"]
    Workspace --> Handler["ModelConfigHandler：解析与可信身份"]
    Handler --> Service["modelconfig.Service：校验 / 加密 / 空间归属 / 预算计价检查"]
    Config["Config：持久化加密主密钥"] --> Cipher["Cipher：AES-GCM"]
    Service --> Cipher
    Service --> Store["Model PostgresStore：Profile与首版事务 / 版本分配 / 工作空间行锁"]
    Store --> Queries["sqlc账户 / 部署 / Profile / 环境绑定查询"]
    Queries --> PG[("PostgreSQL 模型配置表 / project_model_bindings")]
```

账户、部署、Profile版本及环境绑定的Store/Service/HTTP/Web均已接入。绑定以空间和环境为键，指向指定方案版本。更新绑定和更新计价通过同一空间行锁协调，已启用月预算的环境不会因并发改价失去必需价格。当前只保存预算、RPM和TPM配置；模型 Gateway 已接入聊天，配额执行归 G15。完整进度及证据见[G03验证记录](docs/delivery/G03-VERIFICATION.md)。

## 供应商试跑与配置清理

- 在「模型管理 → 供应商账户」点击「测试调用」，输入实际模型名。服务使用保存的地址与密钥发送一条简短的非流式请求，显示结果和耗时。真实试跑可能产生模型用量。
- 供应商账户只有在没有部署引用时才能删除。提示词版本只允许删除未发布、未参加实验且未被 Agent 或会话引用的草稿。草稿删除保留版本编号；原始记录保留在数据库。
- 提示词草稿删除需要迁移 `000011`。本地可用 `make up` 应用迁移并启动服务。

## 聊天执行与验收

Agent 和提示词的版本列表在对应版本旁显示当前发布环境。提示词可从版本行发布、回滚，历史操作在「发布记录」查看。

在「模型管理」创建供应商账户、部署和模型方案。在「Agent 管理」创建或追加版本时选择「模型方案版本」。从主导航进入「聊天」，选择 Agent 和版本后点击「开始聊天」。聊天页侧栏可继续自己的会话，刷新会保留当前会话。「会话历史」提供已保存消息的只读查阅。 在「我的会话」点击删除图标并确认，可永久删除自己的会话、消息与工具调用记录。会话正在生成时，停止或等回复结束后再删除。

```mermaid
flowchart LR
    Web[React 聊天页] -->|POST chat| Gin[Gin SSE Handler]
    Gin --> Run[会话服务 RunTurn]
    Sync[Go 同步 Chat] --> Run
    Run -->|领取租约和读取历史| PG[(PostgreSQL)]
    Run -->|模板与历史| ADK[Eino ADK Runner]
    ADK --> Adapter[Gateway 模型适配器]
    Adapter --> Gateway[主备路由和密级校验]
    Gateway --> LLM[OpenAI 兼容模型]
    ADK -->|model_delta| Run
    Run -->|保存消息和释放租约| PG
    Run -->|事务提交后发送 run_completed| Gin
```

模型片段可在保存前显示。只有事务提交成功才会发送 `run_completed`。一次性 PostgreSQL / Redis、本机 OpenAI 兼容模型替身、桌面 Chrome 的覆盖范围见 [G06 验收记录](docs/delivery/G06-VERIFICATION.md)。

### 删除 Agent

空间 Owner 或管理员可在「Agent 管理」的列表里删除整个 Agent。确认后，服务会在同一事务中清理全部版本、环境发布关系，以及所有成员与这个 Agent 的会话、消息和工具调用记录。若有会话仍持有有效租约，需等生成完成或停止后再删除。

## 协作

采用Issue → 功能分支 → PR → CI → Review → 修复/复审 → Squash合并。main只接收评审后的变更。新克隆可启用本地防误推hook：

```bash
git config --local core.hooksPath .githooks
```

服务端保护、单账号评审限制和实际配置见[仓库治理](docs/process/REPOSITORY-GOVERNANCE.md)。

## 来源与许可

技术参考来自 [Q1mi/kbot](https://github.com/Q1mi/kbot)。固定版本和来源说明见[第三方说明](THIRD_PARTY.md)和[基线记录](docs/reference/BASELINE.md)。项目采用[Apache-2.0](LICENSE)，保留适用的原项目来源与版权说明。

## 知识库检索与 Agent 聊天

1. 在两个终端分别执行 `make up` 和 `make worker`。在知识库页面新建库，填写服务端允许目录中的 Markdown 文件夹并同步。到「文档」和「摄取任务」查看处理结果。
2. 在工具管理中注册「内部 SDK」，点击「填入知识库检索配置」。在工具试跑中输入当前空间的知识库 ID 和问题，例如 `{"kb_id":"<知识库 UUID>","query":"退款多久到账？","top_k":3}`，试跑成功后发布该版本。
3. 创建或追加 Agent 版本时选择模型方案、已发布的检索工具和允许检索的知识库。用这个版本开始新会话，发送问题，在工具结果中查看片段正文、文档 ID 和分块 ID。已有会话继续使用创建时固定的版本。

```mermaid
flowchart LR
    Source[Markdown 目录] --> API[知识库同步 API]
    API --> Queue[Redis / Asynq] --> Worker[摄取 Worker]
    Worker --> WE[Worker Embedding 缓存] --> Store[(PostgreSQL / pgvector)]
    Chat[会话固定的 Agent 版本] --> ADK[Eino ADK]
    ADK --> Scope[工具描述和批次权限检查] --> SDK[知识库检索 SDK]
    Trial[工具试跑] --> Workspace[工作空间归属检查] --> SDK
    SDK --> Retriever[全文与向量检索 / RRF]
    Retriever --> SE[API 查询 Embedding 缓存]
    Retriever --> Store
```

API 与 Worker 从同一份环境配置选择嵌入模型，默认 `local`，无需模型凭据。选择 `openai` 时设置 `ASTERFLOW_EMBEDDER_KIND`、`ASTERFLOW_EMBEDDER_BASE_URL`、`ASTERFLOW_EMBEDDER_API_KEY` 和 `ASTERFLOW_EMBEDDER_MODEL`。当前索引维度固定为 1536。切换模型后需用新模型重建已有文档向量，建议先在新知识库同步并验证。详见 [G10 验收记录](docs/delivery/G10-VERIFICATION.md)。

同一文档在 Worker 处理期间再次修改，可以直接同步新版。Worker 写入分块时在事务中检查正文哈希，已过时的任务在任务列表中显示「已有更新版本」。

## 技能发布、订阅与运行

在「技能管理」新建技能草稿，编辑 YAML 声明和 Markdown 正文。发布时会检查声明引用的工具和知识库是否属于当前空间。在已发布版本的详情中选择「订阅到 Agent」，目标 Agent 的 dev 版本会绑定该技能的具体版本。也可以在 Agent 版本表单中选择技能。

新建会话时选择绑定了技能的 Agent 版本。发送 `/refund 查询这笔订单能否退款` 可显式选择名为 `refund` 的技能。模型成功加载正文后，聊天页会显示技能触发事件。已有会话继续使用创建时选定的 Agent 版本。

```mermaid
flowchart TD
    UI[React 技能管理] --> Access[Gin 身份与工作空间中间件]
    Access --> Handler[SkillHandler]
    Handler --> Skill[skill.Service 发布校验与订阅]
    Handler --> Agent[agent.Service 绑定版本]
    Skill --> References[Tool 服务与 KB 服务]
    Skill --> Versions[(技能版本)]
    Skill --> Subscriptions[(订阅记录)]
    Agent --> Snapshot[(Agent 版本快照与 dev)]
    Chat[会话固定的 Agent 版本] --> Resolve[agent.Service 恢复技能版本]
    Snapshot --> Resolve
    Versions --> Resolve
    Resolve --> ADK[Eino ADK 与 Skill Middleware]
    ADK --> Disclosure[首次发送摘要，触发后返回正文]
    ADK --> Policy[按 Agent 和技能范围校验工具与知识库]
    ADK --> Trigger[技能事件、触发计数与审计记录]
```

本地验收与固定 Final 的实现差异见 [G11 验收记录](docs/delivery/G11-VERIFICATION.md)。
