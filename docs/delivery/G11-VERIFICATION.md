# G11 Skills 阶段验收

## Agent 配置和执行策略

本记录只覆盖已验证的部分。本组其余功能、远程 CI 和评审另行跟踪。

- 运行时的工具策略反复检查同一批调用。使用 Eino、模型替身和本机 HTTP 端点确认开启联网时发出一次请求，关闭时没有外连，整批拒绝后可单独重试内置工具。
- 运行时的步数上限来自会话固定的 Agent 版本。模型同批提出两次工具调用，测试上限为 1 时工具都执行，第二次生成前返回超限；为 2 时读到最终回答。缺少字段和非正数使用 6 步，显式配置 7 可生成第 7 次。
- 正式代码的 engine、tooling、skillrunner、platform/agent、platform/conversation、api 通过 Go 1.26.6 竞态测试。单独的 PostgreSQL 测试运行 TestAgentHTTP、TestRunTurnPinnedSkills、TestToolRegistryHTTP，验证创建、追加和旧会话锁定配置。外部跨境工具试跑子用例未配置，未执行。
- web/admin 的 npm test 通过 11 个文件、98 项测试。npm run build 在临时输出目录完成类型检查与构建。

## 桌面验收

使用单独的 PostgreSQL、Redis、真实 Gin 服务和桌面 Chrome。没有连接日常数据库或真实模型。此环境未启动代码执行 Runner，/readyz 返回 503，未验收代码执行或全栈就绪状态。临时服务已停止。

| 操作 | 结果 |
| --- | --- |
| 新建 Agent | 网络默认关闭，步数 8。空值、0、51、2.5 被表单拒绝。未发布技能不可选。 |
| 选择已发布的 policy v1 和它要求的知识库，关闭联网，上限 3 | 创建成功。快照带 network_policy_set，省略的 allow_network 被正确解释为关闭。 |
| 刷新，重新选择同一 Agent，追加版本 | 回填最新版本的提示词、3 步、禁止联网、知识库和技能。 |
| 再选要求联网的 refund v1 | 显示依赖。关闭联网时后端返回 400，开启并改为 2 步后返回 201。 |
| 刷新后看版本列表、再次追加和取消后新建 | 两版策略独立展示。追加继承最新的 2 步与联网权限，新建重新回到 8 步和关闭联网。 |
| 单独发布 v2 到 dev | 只传递 env 和 version_id。返回 200，刷新后标签和 v2 快照一致。 |

目前 AsterFlow 的追加版本不会自动切换 dev。需要在版本行发起发布。工具按工具 ID 重新解析已发布版本，技能按技能版本 ID 固定。

## 技能触发事件与聊天历史

- 使用桌面 Chrome、真实 Gin、Eino、隔离 PostgreSQL 和 Redis。OpenAI 兼容流、get_order 的 HTTP 服务与 Runner 就绪响应由本机测试替身提供。没有请求真实供应商、业务系统或执行代码。联调结束已停止临时服务。
- 修改前复现 SSE 有技能事件但页面只列工具。会话详情返回的 assistant.tool_calls[].result 和 tool.content 包含技能正文，旧页面可展开看到。
- 新建退款会话，提交 `/refund 帮我查一下订单 ORD-123 现在能退款吗？`。观察到 run_started → prompt_resolved → skill_trigger(refund) → tool_call(get_order) → tool_result(get_order) → model_delta → run_completed。技能名称由实际触发事件提供。模型侧第二次请求收到了技能正文，事件流没有发送该正文。
- 本轮执行区按顺序显示技能和工具，工具结果就地更新。普通回复、未知技能均未出现触发标记。仅触发技能的场景能单独显示；停止慢工具后技能仍保留、工具显示已取消，下一轮清空。本轮状态不会在刷新后重建，历史保留业务工具结果和最终回答。聊天及会话详情页面都未显示内部技能调用或正文。
- 正式工作区 Web 构建和 101 项 Vitest 通过。engine、skillrunner、platform/conversation、api 通过竞态测试。
- 会话详情手写版通过 api/v1、api 和 platform/conversation 竞态测试。独立 PostgreSQL 的 TestVisibleConversationMessages、TestConversationHTTP、TestRunTurnPinnedSkills 通过。成员和管理员的 GET 响应均过滤内置 skill 调用与工具结果，同批业务工具可读，模型回放数据原样保留。
- 已补齐两个 ID 都为空的判断，并合入仅有 tool_version_id 的同名工具样例。手写版通过 TestVisibleConversationMessages、TestConversationHTTP 和 TestRunTurnPinnedSkills。该样例是构造的历史记录。

## 技能触发存储

- Final 允许缺少技能版本 ID。AsterFlow 的 Agent 快照固定技能版本，空值会让审计记录无法说明实际加载的版本。经负责人确认，未发布的 000019 直接使用 `skill_version_id UUID NOT NULL`。存储层执行 `uuid.Parse`，sqlc 1.27.0 重新生成的参数与模型使用 `uuid.UUID`。未增加技能版本外键。
- 改动前以 SQL 直接插入 NULL 成功。改动后隔离 PostgreSQL 返回 23502。正式代码的 TestSkillTriggerMigration 通过 audit.PostgresStore 写入同一会话、同一版本的 user 与 model 两条记录，按版本回读成功。空字符串、非法 UUID、非法来源均被拒绝；直接写入非法来源返回 23514，不存在的会话返回 23503。默认来源、会话删除级联、迁移回退及重建索引也已验证。
- 主 Go 模块使用隔离 PostgreSQL、独立知识库测试库与 Redis 运行 `go test -mod=readonly -race -count=1 ./...` 通过。audit 和 cmd/migrate 的 go vet 通过。临时服务已停止。
- 本地开发数据库保持停止状态，未对日常数据执行迁移。如果其他环境已经应用旧版 000019，应先核对空值记录的真实版本，再通过后续迁移设置 NOT NULL，不能依赖重复执行 000019。

## 技能审计服务与执行器

- 正式工作区采用 service.go。与固定参考对照，五个同类型字符串归入 domain.SkillTriggerInput，减少位置错配。上下文独立传递。服务同步调用存储，记录错误且不向上返回。隔离 PostgreSQL 的 TestSkillTriggerMigration 验证了来源约束 23514、失败日志、失败后无新增行和随后两次成功写入。
- 已核对正式代码的启动装配和执行路径。TestADKSkillTriggerAudit 用真实 Eino 和模型替身验证七种情况。用户点名的技能与实际加载的技能一致时记为 user，模型自行选择或加载另一技能时记为 model。未实际加载、联网被拒或隐藏技能不记触发。未调用外部模型。
- TestRunTurnPinnedSkills 在隔离 PostgreSQL 验证 dev 和订阅切到 v2 后，旧会话仍加载 v1 正文，user 和 model 各写入一条 v1 记录。在测试 schema 拒绝后续插入后，审计服务记录错误，聊天仍返回最终答案，触发表保持两行。
- 在独立 PostgreSQL、知识库测试库与 Redis 上运行主模块 `go test -mod=readonly -race -v -count=1 ./...`，22 个含测试的包通过。6 个依赖真实跨境系统或 Docker 执行环境的用例跳过。audit、engine、conversation、cmd/server、cmd/migrate 的 go vet 通过。临时服务已停止。

## 技能触发计数

- 正式代码沿用固定 Final 的 promauto.NewCounter 和激活顺序，指标名为 `asterflow_skill_triggers_total`。工作区使用 client_golang v1.23.2，固定参考为 v1.19.1。go mod tidy -diff 无差异，engine 和 metrics 的 go vet 通过。尚未开放 /metrics 或连接外部采集服务。
- 已合入 adk_test.go。使用 Eino 和模型替身，从默认注册表读取每次执行前后的差值。四个实际激活场景各增加 1，未加载、联网被拒及隐藏技能均增加 0。模拟触发事件发送失败时计数增加 1，审计记录为 0。
- 主模块使用独立 PostgreSQL、知识库测试库和 Redis 运行 `go test -mod=readonly -race -v -count=1 ./...`，22 个含测试的包通过。6 个依赖真实跨境工具或 Docker 运行环境的用例跳过。临时服务已停止。

## 订阅时创建 Agent 版本和切换 dev

- 固定 Final 的 CreateAgentVersionAndBindDev 同时写入新版本和 dev。AsterFlow 普通追加已约定保留 dev，订阅新增独立入口，沿用已有 sqlc 查询与事务。复用 Agent 父行锁，锁内复核构建快照时使用的 dev 版本，防止后提交的请求覆盖先前更新。
- 候选副本在独立 PostgreSQL 中连续三轮通过 TestAgentCreateAndAppend、TestAppendAgentVersionAndBindDev、TestAgentServiceSnapshotAndPublish 竞态测试。dev 仍在 v1 时从 v2 出发被拒，两个以 v1 为基准的并发请求只提交一个 v3。隔离 schema 的约束强制 dev 写入失败，未留下 v4。空基准、跨空间和失败不回填均通过。临时库已停止。
- 正式工作区合入 TestAppendAgentVersionAndBindDev，使用 Go 1.26.6 和独立 PostgreSQL 重跑 agent、conversation、api 三包竞态测试通过。包含并发基准冲突和强制回滚，真实跨境 HTTP 试跑未配置，跳过该子用例。agent 包 go vet 通过，临时数据库已停止。仅覆盖 Agent 版本与 dev 的持久化，尚未接入订阅 HTTP、关系写入或桌面联调。
- 本机可复现 Go 1.26.6 命令调用 1.27.0 编译器时的版本冲突。使用项目 Makefile 的进程级配置清除继承的 GOROOT 并指定 GOTOOLCHAIN=go1.26.6，无需改 go.mod 或全局终端配置。

## 为 dev 追加技能

- 固定 Final 的 agent.Service.AttachSkillVersion 读取 dev、检查重复、构建新版本。AsterFlow 保留实际快照的 ToolVersionIDs，避免 buildSnapshot 把已有工具重新指向最新发布版本。订阅入口使用现有 GetEnvBinding 和 GetOwnedVersion 先验证归属。
- 原来的 resolveSnapshotSkills 允许绑定两个同名 refund 版本。临时副本中 TestSnapshotSkillNameConflict 在修改前复现，修改后通过。skillrunner.Find 按精确名称命中第一项，新快照因此拒绝同名不同版本。既有快照和历史订阅未改动。
- 临时副本使用独立 PostgreSQL、正式技能与 Agent 存储、工具解析器替身。TestAttachSkillVersion 验证以 dev 的 v1 为基准跳过未发布到 dev 的 v2，追加 v3 并切换 dev，保留既有技能、工具版本与模型配置，旧快照不变。再次绑定返回 v3。跨空间、未发布、同名冲突、网络未授权、缺工具、缺知识库、空版本 ID、缺解析器均未追加版本。临时实例已停止。
- 正式工作区已核对 AttachSkillVersion，合入 TestAttachSkillVersion 和 TestSnapshotSkillNameConflict，Go 1.26.6 运行 agent 包竞态测试（含独立 PostgreSQL）与 go vet 通过。临时数据库已停止。

## 技能订阅 HTTP

- 按固定 Final 的调用顺序在 Gin 接入 ValidateVersion、AttachSkillVersion、Subscribe。使用 Agent 服务返回的规范化 Agent ID。区分 dev 变化和订阅写入失败，后者返回已经绑定的 Agent 版本 ID。两个写入步骤沿用独立提交方式。
- 正式工作区已核对学员手写代码，合入 TestSkillSubscribeHTTP。TestAgentHTTP 和 TestSkillSubscribeHTTP 使用 Gin、项目中间件、真实登录凭据流程和隔离 PostgreSQL。验证 200 响应、大小写 UUID 重试、无令牌 401、无空间或请求错误 400、草稿 400、viewer 403、版本错配与跨空间 404。对锁内冲突使用 Store 替身验证 409，真实并发另见版本事务测试。
- 在隔离 schema 给 skill_subscriptions 增加拒绝插入的约束，POST 返回 500 和已提交的 v3 ID。移除约束后原请求重试，复用 v3 并补齐订阅，数据库没有 v4。临时数据库已停止。正式工作区的 api 和 cmd/server 竞态测试以及 api 静态检查通过。


## 技能订阅桌面联调

- 技能详情页只在已发布版本显示订阅入口。目标 Agent 来自当前工作空间，订阅响应确认 Agent 版本，成功和失败都会使相应版本列表和环境缓存失效。
- 桌面 Chrome 从登录和空间选择进入真实 React 页面，确认草稿 v2 没有订阅按钮。对已发布技能 v1 订阅时，在独立 PostgreSQL 拒绝订阅表插入，页面显示部分成功提示。移除约束后通过同一弹窗重试，复用已绑定的 Agent v2。Agent 管理页的 v2 行显示 dev，数据库只有两份 Agent 版本和一条订阅记录。
- 通过会话接口确认订阅前创建的会话仍固定 Agent v1，订阅后选择 Agent v2 创建的会话固定 v2。此轮使用独立 PostgreSQL 与 Redis，未发起模型请求。临时环境已停止。
- 前端 103 项 Vitest 通过，TypeScript 检查和 Vite 构建通过。

## 组末核对

依据固定 Final `baed6c354e1966cdae7bc5328e771dc50ae6c70b` 的 skill Service、Agent 版本、Eino Skill Middleware 及前端页面，逐项核对 FR-05 与 ENG-024–025。

| 验收项 | 工作区证据 |
| --- | --- |
| 解析、版本、发布 | YAML 声明与 Markdown 正文分存，创建首版走事务，追加草稿保留旧版。新增 `TestPublishChecksDraftReferencesInSkillWorkspace` 验证同空间引用可发布，跨空间工具或知识库使目标版本保留草稿。 |
| 订阅与固定版本 | `TestSkillSubscribeHTTP`、版本事务和桌面联调覆盖已发布校验、dev 更新、并发冲突、幂等补写。 `TestRunTurnPinnedSkills` 在 dev 更新后仍按旧会话指定的技能版本运行。 |
| 摘要、正文和触发方式 | `TestADKSkillMiddleware` 覆盖首轮只向模型提供摘要、点名及模型自主触发、手动技能隐藏、无联网权限时阻止加载。正文在成功触发后通过工具消息回到模型。 |
| 工具、知识库、联网策略 | `TestADKActiveSkillToolVisibility`、`TestADKActiveSkillPolicy`、`TestADKToolNetworkPolicy` 验证激活后可见工具收窄、整批预检及实际调用校验、知识库交集和联网策略。 |
| 页面、事件、审计 | 技能管理与会话事件已做隔离桌面验收。`TestRunTurnPinnedSkills` 核对实际版本与用户/模型触发来源，审计写入失败时聊天仍能完成。 |

AsterFlow 保留固定 Final 的版本快照、Eino 渐进披露和订阅流程。HTTP 使用已批准的 Gin。订阅追加快照时保留原有工具版本，dev 锁内复核防止覆盖，数据库唯一约束防止重复订阅。按名称加载的技能在同一快照内拒绝同名不同版本。触发审计使用必填的技能版本 UUID。

本轮在独立 PostgreSQL、知识库测试库和 Redis 上复跑主 Go 模块全量竞态测试，22 个测试包通过。另单独复跑新增发布回归。103 项前端测试与构建通过。桌面证据来自本组两次隔离联调，模型交互使用替身。真实 Crossborder 和 Docker 沙箱共 6 个用例未启用。远程 CI、评审与合并随 PR 跟踪。
