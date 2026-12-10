# AsterFlow

AsterFlow 是一个可在本机部署的企业 Agent 平台，也是配有源码分支的中文自学课程。用同一个订单号，可以从管理台跟踪模型选择工具、查询库存、等待人工批准、恢复执行和保存结果的全过程。保险案例使用独立的工作空间和业务数据库。

## 第一次启动

准备 Git、Make、OpenSSL 和已运行的 Docker Engine 或 Docker Desktop，使用支持 `up --wait` 的 Compose v2。首次构建需要联网拉取镜像和锁定的依赖。管理台与业务服务都在容器内构建，默认使用随项目提供的模型和模拟业务数据，无需申请模型密钥。

~~~bash
git clone --branch codex/asterflow-final https://github.com/yz1qaq/asterflow.git AsterFlow
cd AsterFlow
make up
~~~

| 打开位置 | 可以做什么 |
| --- | --- |
| [项目控制台](http://127.0.0.1:18765/) | 使用 `teacher@asterflow.local` 和 `admin12345` 登录，切换工作空间，管理 Agent、工具、知识库、评测与审计 |
| [课程手册](http://127.0.0.1:18765/learn/) | 浏览六章课程，查看每节对应的源码、分支差异和后端调用链 |
| [第 03 节在线实验](http://127.0.0.1:18765/learn/#03/lab) | 修改 JSON，发送真实请求，检查订单金额、理赔责任和逐条 SSE 事件 |
| [就绪检查](http://127.0.0.1:18765/readyz) | 确认应用能连接所需服务 |

换端口时运行 `ASTERFLOW_PORT=18775 make up`，并在后续验收命令中使用同一端口。首次启动可用 `TEACHER_PASSWORD='自选密码' make up` 设置课堂管理员密码。已创建的账号保存在数据库中。运行脚本会在 `.runtime/classroom.env` 生成本机服务凭据。迁移到另一台机器时让这份文件与数据卷一起备份。

## 用一笔业务走通平台

1. 打开课程第 03 节，先选「最终版数据流」。点「读取订单」可定位到 Go 函数，点「回写结果」可看到工具试跑如何保存输入、输出、耗时和状态。
2. 进入「动手验收」。选「查询电商订单」，运行后查找订单 `TTS-20260801-1001` 的 `amount: 129.99` 和 `currency: USD`。把订单号改成不存在的值，试跑记录会包含业务服务的 404。
3. 选「跟踪理赔会话的四个工具」。展开 `tool_call` 查看入参，再看对应 `tool_result`。理赔单 `CLM-2026-0001` 的申报金额为 6800 CNY，扣除 500 CNY 免赔额后，可赔上限为 6300 CNY。
4. 体验人工审批时，在控制台切到「跨境电商运营平台」，在会话中选择「供应链协同 Agent」，在首轮任务表单保留默认订单 `TTS-20260801-1001` 和调拨目标，选择「审批后执行」，点击「发起任务」。展开返回的审批卡并点击「批准并执行」后，Worker 使用已保存的检查点和已批准参数恢复原工具调用。业务服务在同一笔数据库事务中保存库存和幂等回执。

若要用终端复核，下面的命令需要 Python 3.9 或更高版本。详情可在控制台按会话 ID 查找。

~~~bash
make smoke        # 4 个工具样例、2 个流式会话，以及两个空间中的评测数据
make demo         # 执行上述验收，再批准一笔模拟调拨，重复执行会重用业务回执
make ps           # 查看课堂容器和迁移结果
make logs         # 跟踪日志，Ctrl+C 退出
make down         # 停止课堂，保留数据库与对象存储卷
~~~

## 切换分支学习

仓库有 23 个课时分支和一节完整发行版。每节手册包含新增功能、逐段说明、可展开的真实函数及行号、逐文件 Git 补丁、最终版操作入口与后端数据流，以及可单独运行的验收命令。在「分支变更」中选择一个文件，再在「逐段导读」选择函数、声明或补丁段落，即可定位对应变更。该导读从源码注释、实际调用、配置项与 SQL 中提取。点击「逐段读源码」中的行号可定位带有课程讲解的关键语句。「标记已学完」将进度保存到当前浏览器。

~~~bash
git switch course/06
git diff lesson-06-start..course/06
go test ./internal/runtime/engine ./internal/api
git switch codex/asterflow-final
~~~

| 章 | 课时 | 这一章要解决的问题 |
| --- | --- | --- |
| 工程骨架与业务边界 | 01–04 | 会话绑定哪个版本，调拨如何幂等，订单怎样变成 HTTP 工具，空间权限在哪里检查 |
| 模型与工具运行时 | 05–09 | 模型网关、SSE、工具发布、独立沙箱和 ReAct 循环怎样一起工作 |
| 知识、技能与版本 | 10–14 | 文档如何摄取和召回，Prompt 与 Skill 如何生效，发布环境如何选择快照 |
| 持久化与人工审批 | 15–17 | PostgreSQL 记录什么，敏感调用在哪里暂停，Worker 怎么从审批卡恢复执行 |
| 安全、观测与评测 | 18–20 | 护栏如何影响执行，怎样检索审计与追踪，样本如何参与发布验收 |
| 协议集成与交付 | 21–24 | A2A 和飞书如何接入，容器如何装配，最终版如何端到端验收 |

若想边切分支边保留讲解，可在另一个终端运行 `make study`，再打开 [独立课程窗口](http://127.0.0.1:18764/)。该命令在临时目录提供一份静态手册，启动时定位当前课程分支。它支持从完整 Git 克隆中的任一课程分支启动。业务在线实验由完整发行版的 `make up` 提供。

每个 `course/NN` 指向这一节的完成代码，`lesson-NN-start` 指向对应起点。部分后期课在独立快照中演示协议或交付，手册以本节起点计算差异。第 24 节将第 23 节的交付快照与完整发行版对照。修改课程内容后，在发行分支运行 `python3 study/build.py` 重新提取源码和差异。全量克隆会取得所需的分支与标签。

## 仓库和数据

| 路径 | 内容 |
| --- | --- |
| [web/admin](web/admin) | React / TypeScript 管理台，包含业务会话、审批卡和运维页面 |
| [study](study) | 课程清单、静态阅读器、源码提取脚本和可离线查阅的补丁 |
| [cmd](cmd)、[internal](internal) | Gin API、Agent 运行时、异步 Worker、工具注册与执行、沙箱 Runner，以及命令行客户端 |
| [migrations](migrations) | 平台表、版本快照、会话、审批、评测等 PostgreSQL 迁移 |
| [projects/crossborder](projects/crossborder)、[projects/insurance](projects/insurance) | 两个独立 HTTP 服务，各自提供模型模拟器、工具、知识资料与业务规则 |
| [电商种子](projects/crossborder/internal/service/seed.json)、[保险种子](projects/insurance/internal/service/seed.json) | 订单、库存和账单，以及保单、理赔与风险案件的初始状态 |
| [datasets/frontend](datasets/frontend) | 课堂可编辑的 HTTP / SSE 请求、期待的字段和工具调用顺序 |
| [datasets/backend](datasets/backend) | 电商 3 条、保险 4 条 JSONL 业务评测样本。首次启动向两个空间各导入 1 条可自动执行的用例，5 条人工审批样例随文件交付 |
| [compose.yaml](compose.yaml)、[deploy](deploy) | 容器编排、数据库初始化和可选观测服务 |
| [scripts/smoke.py](scripts/smoke.py) | 与课堂共用数据的接口与审批验收脚本 |

默认创建两个工作空间、4 个 Agent、17 个工具、6 个 Skill 和 4 个知识库。平台数据、跨境电商数据、保险数据使用同一个 PostgreSQL 实例上的三个数据库。两个业务服务各有自己的数据库账号，业务快照与回执通过事务持久化。PostgreSQL、Redis 和 MinIO 随 Compose 启动。平台 API 与 Worker 通过独立服务执行代码工具。

## 开发、追踪与业务接入

开发机使用 Go 1.26.6 及 Node.js 22。下面的检查覆盖平台、业务服务和管理台。数据库契约测试使用独立测试库与 Docker 容器。

~~~bash
make test
(cd web/admin && npm ci && npm test && npm run build)
make test-integration
~~~

需要把一次会话同 Langfuse 的模型、工具和审批记录关联时，运行 `make up-tracing` 和 `make demo`。打开 [本地 Langfuse](http://localhost:3000/)，使用 `admin@asterflow.local` 和 `admin12345` 登录。观测配置和操作见[追踪实验](docs/labs/langfuse-a2ui-demo.md)。

这套发行版从独立的数据库和卷启动。用于实际业务时，可在控制台为相应工作空间配置模型提供方、Deployment 与 Profile，将 Agent 的 REST 工具指向业务 API，并在服务端配置允许访问的主机。两个示例模型按固定规则给出可重复的课堂响应，业务样例及账号均为模拟数据。外部服务凭据、HTTPS、对外访问权限和备份策略由部署方配置。原生沙箱 Runner 通过 Docker socket 创建受限容器，部署时应为它使用独立的受信 Docker 环境。[运行配置](docs/runbook.md) · [架构](docs/architecture.md) · [来源与许可](NOTICE.md)
