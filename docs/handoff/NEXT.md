# G11 Skills

**当前接续点：G11 已完成本地组末验收。** 代码以固定 Final 对照核对，验收覆盖技能发布、订阅、会话固定版本、L1/L2、运行时策略、事件与触发审计。详见 [组末核对](../delivery/G11-VERIFICATION.md#组末核对)。远程 PR 与 CI 待跟踪。下一需求组为 G12 / ENG-026–027，先定位敏感工具的执行边界和审批入口。下方保留 G11 实现记录。

G11 / ENG-024：已写入 000017_skills 上下迁移，正式文件通过独立 PostgreSQL 的 TestSkillTablesMigration（建表、拒绝重复版本、订阅、回退和重建）。解析器已对齐 gopkg.in/yaml.v3，domain 编译和技能解析测试通过。三个技能查询和 sqlc 生成文件已保存。已保存构造函数与 CreateSkillWithVersion，含首版归属和序号校验。GetSkill、GetSkillVersion 和行转换已保存。Service.CreateSkill 已保存。POST /api/v1/skills 已保存。GET /api/v1/skills 已保存。桌面「开发资源 → 技能管理」已接入列表、新建草稿、Markdown 预览与服务端校验反馈。真实 Chrome、Go、隔离 PostgreSQL/Redis 下已验证创建、刷新回读、无效 YAML 和切换到空空间。GET /api/v1/skills/:skill_id/versions 已保存。桌面管理端可点击技能名称访问 /skills/:skillID，默认展开最新版本，查看声明 JSON 和 Markdown 正文。真实 Go API、临时 PostgreSQL/Redis 和桌面 Chrome 已验证新建 v1、刷新详情、返回列表、切换 v2/v1 和跨空间 404。v2 为隔离数据库预置。管理端构建及 93 项既有测试通过。本轮布置追加版本的 CreateSkillVersion SQL 和 PostgresStore.CreateSkillVersion。候选已通过 sqlc 和隔离 PostgreSQL 实测（v1/v2 正文分别回读，重复编号报 23505）。现已确认追加 SQL、sqlc 生成方法和 PostgresStore.CreateSkillVersion 均已保存。本轮布置 Store 接口签名和 Service.CreateVersion，候选在临时 PostgreSQL 验证追加 v2、前版回读、跨空间及无效声明不写入。Service.CreateVersion 已保存。本轮布置 Gin 的 SkillHandler.CreateVersion 和 POST /api/v1/skills/:skill_id/versions。候选在 Gin 和隔离 PostgreSQL 中验证追加 v2 返回 201、回读两版、缺 token 401、viewer 403、跨空间 404、无效正文及未知字段 400。SkillHandler.CreateVersion 和 POST 路由均已保存。桌面详情页可从指定历史版回填声明和正文并追加草稿，成功后展开新版本。临时 PG/Redis、真实 Gin API 和 Chrome 已验证 v1→v2、刷新、从 v1 再追加 v3、三版正文各自保留、声明往返、无效 YAML 修正后重试及 viewer 只读/POST 403；管理端构建与既有 93 项测试通过。本轮布置 UpdateSkillVersionStatus SQL 和 Store，候选已在临时 PostgreSQL 验证仅 v2 变为 published、v1 保留 draft、错误 ID 和未知版本均返回错误。UpdateSkillVersionStatus 的 SQL、生成方法和 Store 均已保存。

**2026-12-12 · G11 / ENG-024**　已布置 ValidateVersion、复用技能空间归属检查及 GetSkillVersion 错误分类。候选在独立 PostgreSQL 验证同空间不同技能、跨空间、草稿与发布状态、非法及未知版本 ID，既有 API 测试通过。当前手写版已保存 getSkillInWorkspace、ListVersions 和 ValidateVersion。ValidateVersion 错配时已返回 ErrSkillNotFound，7 个回归用例全部通过。GetSkillVersion 已正确区分非法 UUID 和无匹配记录，两个用例及技能包现有测试通过。postgres_store.go 仍有未调用的 notFound，可顺手清理。

**2026-12-12 · G11 技能引用检查**　已布置 ToolExistsByName、ToolChecker、KBChecker 与启动装配，复用 kb.Service.KBExists。候选在源码副本通过 tool、kb、skill、cmd/server 测试，隔离 PostgreSQL 验证工具按空间和名称精确匹配、知识库归属、知识库缺失、查询取消。已核对手写的 toolChecker、kbChecker 和 main 装配，tool、kb、skill、cmd/server 现有测试通过。

**2026-12-12 · G11 发布服务**　布置 frontmatterOf 和 Service.Publish，保留手写字段 toolChecker，两类引用复用一次 GetSkill。候选在临时源码副本和独立 PostgreSQL 验证 9 个发布场景，含 8000 与 8001 汉字、缺名称或描述、工具与知识库缺失或跨空间，失败保留草稿。frontmatterOf 和 Publish 已保存，技能包和 cmd/server 现有测试通过。手写发布服务已通过隔离 PostgreSQL 的九项内容与引用校验场景。

**2026-12-12 · G11 发布接口**　布置 SkillHandler.Publish 和 POST /api/v1/skills/:skill_id/publish。源码副本中用 Gin、实际服务和独立 PostgreSQL 验证只发布选中 v2、未授权 401、viewer 403、跨空间和错配 404、错误请求及无效引用 400、数据库错误 500。已核对手写 Handler 和路由。管理端可按版本 UUID 发布草稿，失败在对应版本内显示原因，成功后重新查询版本列表。已保存代码通过 skill、API 和 cmd/server 相关 Go 测试、95 项前端测试、类型检查与构建。用临时 PostgreSQL、Redis、真实 Gin 和桌面 Chrome 验证：缺少 get_order 时返回 400 并保留草稿，选中 v2 发布后刷新仍为 v1 草稿、v2 已发布、v3 草稿，跨空间 404，viewer 无发布入口且直接 POST 返回 403。下一步按固定参考实现 Agent 订阅指定已发布技能版本，尚未接入运行时。

**2026-12-12 · G11 订阅存储**　已布置 domain.SkillSubscription、CreateSkillSubscription 与 ListSubscriptionsForAgent SQL、PostgresStore 两个方法和 Store 签名。候选仅在临时副本完成 sqlc 生成和独立 PostgreSQL 验证，先订阅 v2 再订阅 v1 按插入顺序读回，其他 Agent 返回空列表，非法或不存在的版本 ID 被拒绝。已核对学员的领域类型、SQL、sqlc 生成文件、Store 实现和接口，skill 与 cmd/server 现有测试通过。手写 Store 在隔离 PostgreSQL 读写回归通过。

**2026-12-12 · G11 订阅服务**　Service.Subscribe 已手写并核对。临时副本按固定参考执行先查再写，使用数据库返回的规范 ID 和项目已有错误类型。独立 PostgreSQL 验证顺序重试不重复、同技能其他版本可追加、不同 Agent 分开、错配版本与草稿不写入。受控并发让两个请求都先读到空列表，复现同一订阅写入两行。已在手写版本副本复现双写。

**2026-12-12 · G11 订阅并发去重**　已核对 000018_skill_subscription_unique 上下迁移、CreateSkillSubscription 的 ON CONFLICT (agent_id, skill_id, version_id) DO NOTHING 和 sqlc 生成文件。此处小幅偏离固定参考以解决先查再写的并发重复，保留 Go 调用链和不同版本并存。临时副本 sqlc 及独立 PostgreSQL 验证两个请求均先查空，修复前两行、修复后两个请求成功且只有一行，不同版本和不同 Agent 互不影响。回退保留订阅。未改日常库，有旧数据时先检查重复。已在 cmd/migrate/skill_test.go 增加 TestSkillSubscriptionUnique。正式文件通过独立 PostgreSQL 的技能迁移测试（-race），包括双连接并发、不同版本与 Agent、23505 和回退，skill 与 cmd/server 现有测试通过。日常库迁移版本未核实。

**2026-12-12 · G11 技能读取**　已核对 internal/platform/skill/service.go 的 Spec、GetSpec、SpecsForAgent。临时副本和独立 PostgreSQL 验证按 ID 读旧版正文、草稿状态、声明字段、订阅顺序、空结果、缺失版本和损坏声明。固定参考中 Agent 构建和恢复快照都按具体 SkillVersionIDs 调用 GetSpec，并不依赖实时订阅列表。已在 internal/platform/skill/service_test.go 增加 TestGetSpec 和 TestSpecsForAgent，技能包现有与新增用例均通过。

**2026-12-12 · G11 Agent 读取技能**　已核对 agent.SkillResolver、Service.skills、ConfigureSkillResolver 和 cmd/server/main.go 中的启动装配。Final 用构造函数注入，当前项目创建 agentService 早于 skillService，故沿用 ConfigureKBResolver 的启动方式，保留按版本读取的接口。临时源码副本通过 skill、agent、cmd/server 测试，用真实 skill.Service 与替身 Store 验证注入不查询、按版本 GetSpec 读取。已保存版本的 skill、agent、cmd/server 测试在隔离环境通过。

**2026-12-12 · G11 技能快照写入**　已核对手写 VersionInput、AgentSnapshot、GetToolMeta 与 resolveSnapshotSkills。固定参考在 buildSnapshotJSON 内校验，本项目按已有习惯抽出方法，由 buildSnapshot 在工具和知识库验证通过后调用。临时副本通过工具、Agent、API 和服务测试，独立 PostgreSQL 配合依赖替身验证创建与追加、版本去重、网络默认和显式 false、依赖缺失、草稿、越界、非法或不存在的版本、失败不占用版本号。已将网络策略序列化、技能权限校验和错误链回归并入 internal/platform/agent/service_test.go。此前手写版缺 NetworkPolicySet: true，GetToolMeta 报错的 fmt.Errorf 少传 id，测试复现网络策略丢失、%w 缺参数和错误链丢失。另有 sjill 拼写和 boundKBs 预分配容量问题。四处修正先在临时副本验证，独立 PostgreSQL 下工具、Agent、API 和启动包均通过。四处修正现已保存，正式文件 TestSnapshotNetworkPolicy 和 TestSnapshotSkillBindings 重跑通过。

**2026-12-12 · G11 运行时技能快照**　已核对 internal/runtime/skillrunner/runner.go 的 Spec、engine.AgentSnapshot 与 RunInput、agent.Service.GetRuntimeSnapshot、conversation.AgentVersionChecker、Create 和 RunTurn，已手写。运行时快照嵌入 domain.AgentSnapshot，另存不参与 JSON 序列化的 Skills。临时副本用独立 PostgreSQL（含 000017 和 000018）、真实技能服务和替身 Runner 验证 dev 与订阅改为 v2 后旧会话仍传入 v1、策略默认和显式禁止、无解析器、草稿、跨空间及缺失版本拦截。正式 TestRunTurnPinnedSkills 已并入 conversation/chat_test.go，独立 PostgreSQL 运行通过，agent、conversation、runtime/...、cmd/server 通过。

**2026-12-12 · G11 Eino Skill Backend**　已核对手写 Backend、NewBackend、List、Find、Get 以及 go.mod/go.sum 中的 doublestar/v4 v4.10.0。正式 internal/runtime/skillrunner/runner_test.go 已加入 TestBackendPinnedSkills。固定版本、名称和描述、空目录、未知名称通过，go test -mod=readonly -count=1 ./internal/runtime/... 通过。

**2026-12-12 · G11 显式选择与技能正文**　已核对手写的 DetectExplicit 与 L2Message。候选 TestDetectExplicit、TestL2Message 已并入 internal/runtime/skillrunner/runner_test.go，三项测试及 go test -mod=readonly -count=1 ./internal/runtime/... 通过。

**2026-12-12 · G11 本轮技能目录**　已核对手写 explicitSkillFromMessages 和 skillBackendForTurn。筛选用例已合入 internal/runtime/engine/adk_test.go，TestSkillBackendForTurn 和 engine、skillrunner 包正式重跑通过。

**2026-12-13 · G11 Eino Skill 工具接入**　已核对手写 configureSkills、runADK 和内置工具事件路径。联网条件已修正为 `spec.RequiresNetwork && !in.AllowNetwork`。测试已合入 internal/runtime/engine/adk_test.go，手动、自动、联网允许和拒绝、隐藏技能、共存、重名、触发事件发送失败均通过，engine 和 skillrunner 现有测试通过。使用真实 Eino 和模型替身，未接外部模型。此前的五文件差异与完整 runADK 仅作历史参考，勿重复应用。

**2026-12-17 · G11 技能激活与可见工具**　已核对手写的 activateSkill、activateSkillSnapshot（本地方法名）、BeforeModelRewriteState、BuildContent 和 runADK。读取技能已修正为 RLock/RUnlock。TestADKActiveSkillToolVisibility 已合入 internal/runtime/engine/adk_test.go，验证工具取交集、空白名单、激活失败保留原目录和同一 Executor 多轮独立。手写版 engine、skillrunner 通过 -race。UseChinese 仍待补，已包含在下一份差异。

**G11 激活技能后的执行权限 · 已核对**　手写 currentPolicy、checkCall、AfterModelRewriteState、denial 和 UseChinese 已保存。已合入 TestADKActiveSkillPolicy，模型替身与 Eino 验证隐藏工具、超出技能范围的知识库、同批刚激活技能后的越权调用均被拦截，重试只执行一次。正式 engine、tooling、skillrunner 通过 -race。

**G11 工具联网权限 · 手写版已验证**　checkCall 会先校验工具联网权限，只有 !identity.KBScoped 时才跳过知识库校验。助手已将联网测试合入 engine、tooling 和 api 的现有测试文件，按学员实现调用 sourceRequireNetwork（不要重新套用旧补丁）。engine、tooling、skillrunner 通过 -race。真实 Eino 搭配模型替身和本地 HTTP 服务验证禁用联网时零请求、允许时一次、越权整批拒绝及 SDK 重试。隔离 PostgreSQL 的 TestAgentHTTP、TestToolRegistryHTTP 和 TestRunTurnPinnedSkills 通过，未连接外部跨境服务或真实模型。

**G11 最大步数 · 手写版已验证**　学员已将 MaxSteps 从 VersionInput 写入版本快照，经 RunTurn 和 RunInput 交给 Eino MaxIterations。助手已把 [配套测试](next/G11-max-steps-test.diff) 合入现有测试文件，无须重套差异。正式工作区通过 engine、tooling、skillrunner、platform/agent、platform/conversation、api 的 -race，隔离 PostgreSQL 的 TestAgentHTTP、TestToolRegistryHTTP 和 TestRunTurnPinnedSkills 通过。Eino 搭配模型替身验证两次同批工具调用只消耗一次模型生成，限制 1 步时已执行的工具不会回滚，2 步可完成总结。空值、非正数和旧快照按 6 步执行。

**G11 Agent 版本表单 · 桌面联调完成**　已更新管理端 agents.ts、skills.ts、AgentsPage.tsx、styles.css 和 agents.test.ts，见 [阶段验收](../delivery/G11-VERIFICATION.md)。新建默认禁止联网、8 步，追加继承按版本号倒序的最新配置，技能固定已发布版本，提示依赖。Vitest 98 项与 Web 构建通过。桌面 Chrome、实际 Gin API、独立 PostgreSQL 与 Redis 验证了创建、权限冲突、追加、刷新及单独发布到 dev。无真实供应商调用。

**G11 技能触发 · 桌面联调通过**　对照固定 Final 的 ConversationsPage.tsx，聊天界面的本轮执行按 SSE 到达顺序接受 skill_trigger、tool_call 和 tool_result。内置技能取 data.name，按 seq 识别，工具按 call_id 配对。聊天和会话详情在管理端读取时过滤内置 skill 的调用与结果，保留业务工具。刷新后恢复历史，不从调用请求推断已激活。实测与浏览器、模型替身边界见 [阶段验收](../delivery/G11-VERIFICATION.md)。

**G11 会话详情响应 · 已验证**　visibleConversationMessages 已补齐 ToolID 和 ToolVersionID 两个空值条件，和网页过滤一致。已将 [补充用例](next/G11-skill-history-version-test.diff) 合入 chat_test.go，正式代码通过 TestVisibleConversationMessages、TestConversationHTTP 和 TestRunTurnPinnedSkills。独立 PostgreSQL 的原始历史保留，GET 响应过滤内置技能。

**G11 技能触发存储 · SQL 与 PostgresStore 已验证**　000019、audit.sql、sqlc 与 audit.PostgresStore 已保存。用户要求每条触发记录必须携带技能版本。与固定 Final 的差异是 skill_version_id 使用 UUID NOT NULL，Go 直接解析必填 UUID。已在 cmd/migrate/skill_test.go 合入 Store 和迁移测试，见 [阶段验收](../delivery/G11-VERIFICATION.md)。[迁移](next/G11-skill-triggers.diff)、[迁移用例](next/G11-skill-triggers-test.diff)、[Store](next/G11-audit-store.diff) 及 [Store 用例](next/G11-audit-store-test.diff) 仅留作对照，无须重套。

**G11 技能触发审计服务 · 已验证**　学员已将文件命名为 internal/platform/audit/service.go。助手把五个字符串参数归入 domain.SkillTriggerInput，Service 与 PostgresStore 共用，ctx 单独传递。已将 [审计测试](next/G11-audit-service-test.diff) 合入 cmd/migrate/skill_test.go。实际代码在隔离 PostgreSQL 上验证无效来源记日志并保留 0 行，之后 user、model 各成功一行。G11 只依赖 SkillTriggerStore，G16 再补通用审计日志。

**G11 技能触发运行时 · 已验证**　学员已保存 executor.go、adk.go、skills.go 和 cmd/server/main.go。启动时 WithAudit 注入服务，BuildContent 成功发送技能事件后记录实际加载版本。已将 [运行时测试](next/G11-skill-audit-engine-test.diff) 合入 engine/adk_test.go 和 conversation/chat_test.go。[手写差异](next/G11-skill-audit-engine.diff) 仅留作对照。实际代码已通过 Eino、模型替身与隔离 PostgreSQL 验证，见 [阶段验收](../delivery/G11-VERIFICATION.md)。

**G11 技能触发计数 · 已验证**　学员已在 engine/skills.go 的 BuildContent 激活后、发送事件前增加 SkillTriggers.Inc。[示例](next/G11-skill-metric.diff) 和已合入 adk_test.go 的 [测试](next/G11-skill-metric-test.diff) 不必再套。实际使用 client_golang v1.23.2，固定参考为 v1.19.1，未改学员依赖。实际代码通过默认注册表计数和主模块竞态测试，见 [阶段验收](../delivery/G11-VERIFICATION.md)。G17 接入 /metrics 与采集。

**G11 订阅技能的 Agent 版本事务 · 已验证**　正式 Store 与 PostgresStore 的 AppendAgentVersionAndBindDev 已手写，普通追加保留 dev。已将 [测试](next/G11-agent-bind-dev-test.diff) 合入 postgres_store_test.go，[手写差异](next/G11-agent-bind-dev.diff) 仅供对照。隔离 PostgreSQL 的三包竞态测试通过，详见 [阶段验收](../delivery/G11-VERIFICATION.md)。后续给出验收命令时沿用 Makefile 的 `env -u GOROOT GOTOOLCHAIN=go1.26.6 go`，避免不同版本混用。

**G11 为 dev 追加技能 · 已验证**　已核对正式 agent.Service.AttachSkillVersion(ctx, workspaceID, agentID, skillVersionID, actor) 与 resolveSnapshotSkills。已将 [回归测试](next/G11-attach-skill-test.diff) 合入 service_test.go 并在独立 PostgreSQL 通过。[上次差异](next/G11-attach-skill.diff) 仅供对照。

**G11 技能订阅 HTTP · 已验证**　正式工作区已核对 NewSkillHandler、Subscribe 和 Gin 路由，合入 TestSkillSubscribeHTTP。隔离 PostgreSQL 下验证了权限、版本归属、草稿、并发冲突响应和订阅补写。候选 [差异](next/G11-skill-subscribe-http.diff) 和 [测试](next/G11-skill-subscribe-http-test.diff) 仅供对照。验收证据见 [G11 阶段记录](../delivery/G11-VERIFICATION.md)。

**G11 技能订阅桌面联调 · 已验证**　技能详情的已发布版本提供「订阅到 Agent」。桌面 Chrome 使用真实 Gin、独立 PostgreSQL 与 Redis，验证草稿入口隐藏、数据库写入失败后的提示与手动重试、Agent 管理页 v2 的 dev 标签和新旧会话的版本固定。前端测试 103 项及构建通过。已纳入本组组末核对。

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
| Agent 快照工具/技能/知识库引用 | 工具、技能版本和知识库范围均已接入 Agent 与会话执行 | G07/G10/G11 |
| agent_endpoints | 未建表 | G09 |
| teams | 未建表 | G13 |
| skill_triggers | 已接入运行时触发审计，独立 PostgreSQL 验证版本与来源 | G11 |
| checkpoints | 未建表 | G12 |
| conversation_runtime_configs 独立表 | 暂用 conversations.runtime_config_json | 已固化版本；必要时再迁移 |
| model_call_logs / OTel | 未建 | G17 |
| 额度预留 | 仅 ErrQuotaExceeded | G15 |
| 审批/A2UI | 聊天仅完成/失败/取消 | G12 |
| WebSocket | G06 事件流目前只有 SSE 接入 | G19 接入身份/Origin/断连，G20 核对协议一致性 |
| mockllm / CLI / SDK / 部署 | 未做 | G20/G21/G22 |
| prompt_usage_logs | 未建 | G16 审计事实与查询；G17 验证可观测性关联 |

每组验收必须逐项标注“已实现”或“归到 Gxx”，G22 汇总核对。
