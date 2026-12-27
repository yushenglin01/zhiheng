# 知衡 1.4.0 技术设计与开发

## 运行单元

```text
企业浏览器 ── HTTPS ── 内网反向代理 ── 127.0.0.1:8710
                                            │
                                app  Go + 内嵌 Vue 3
                                ├─ 平台 PostgreSQL（db）
                                ├─ Rill Runtime（rill）── DuckDB
                                ├─ 获批 PostgreSQL、MySQL、MariaDB、ClickHouse 业务视图
                                └─ 可选内网 OIDC、模型、知识、工具、消息中继
```

源系统和企业服务由现场提供。安装包仅部署 app、db、rill 三个容器。数据库和引擎只位于内部网桥。app 的 8080 提供 SPA 与 API，专网 .10 的 8081 单独提供引擎用的公钥和签名快照。Rill 只能读取项目卷。数据库卷保存业务状态。Rill 的运行目录和 DuckDB 缓存位于临时盘，重启后从在用版本重建。应用和引擎以 UID 65532 运行，根文件系统只读。

| 层 | 实现 | 关键位置 |
| --- | --- | --- |
| 页面 | Vue 3.5.48、TypeScript、Pinia 3.0.4、Vue Router 4.6.5、Vite 7.3.8 | `web/src/App.vue`、`web/src/views`、`web/src/stores` |
| 组件 | Element Plus 2.14.10 按需加载 ElMessage、ElMessageBox。自研业务组件、CSS 和 SVG 图表，图标用 [Lucide Vue](https://lucide.dev/guide/vue) | `web/src/api.ts`、`web/src/components`、`web/src/chart.ts`、`web/src/styles` |
| HTTP | Go、Gin 1.11.0、标准库私有服务与静态资源嵌入 | `cmd/platform`、`internal/server`、`internal/ui` |
| 持久化 | GORM 1.31.1、pgx 5.9.2、平台 PostgreSQL 18.7 | `internal/store`、`deploy/init.sql` |
| 数据接入与查询 | 多引擎只读抽取、CSV 校验、Rill Runtime 0.93.7 原版二进制 | `internal/data`、`internal/core`、`internal/rill` |
| 登录、问答与网络 | 本地会话与 OIDC，规则和模型规划器、检索适配器，统一出站连接策略 | `internal/auth`、`internal/agent`、`internal/netpolicy` |

系统面向企业内网单机部署，一个应用进程管理默认空间和最多 8 个独立工作空间。Rill 专注语义计算。任务、知识、问数编排、权限和报表调度在平台内部实现。可独立使用本地规则和文本检索，无需外部模型。采用自有 UI 和代码，不依赖上游平台前端、数据库或云端控制面。

## 数据源到 Rill

1. 管理员选择已批准的目标、表和字段。连接保持只读并检查高权限角色。表与列逐个按 PostgreSQL 标识符转义，通过 COPY 导出受限行数。MySQL、MariaDB 和 ClickHouse 执行[各引擎的只读检查](connectors.md)，结果与 UTF-8 CSV、PostgreSQL 进入相同的校验、字段推断和快照流程。每份快照保存校验摘要，列用稳定的 `c0`、`c1` 等键表示。
2. 管理员保存草稿并显式发布。草稿与在线语义分开，发布和刷新使用版本检查、行锁与部分唯一索引，同一数据源仅一项待发布或构建中的任务。发布接口返回排队状态，界面轮询版本。后台任务独立于请求上下文。
3. 编译器从通过验证的语义生成 `rill.yaml`、DuckDB 连接器、`zh_input` 与 `zh_fact` 模型、`zh_view` 指标视图、受限的 `zh_link` 关联视图和 `zh_explore`。SQL 由固定的表达式生成。客户端与模型只能提供有限查询条件。数字按 DECIMAL(28,8) 转换，维度保留文本。显示层以 JavaScript 数值格式化，业务账务以独立对账为准。
4. 候选实例 `zh_v3_<发布号>`（独立空间为 `zh_s<空间号>_v3_<发布号>`）以签名地址从专网获取规范化快照。只有构建中版本与当前生效版本有资格读取。映射部门、业务日期和列级权限，由引擎加载并试查。成功且源版本及发布人权限未变，方可切换在线版本。失败写入发布状态并保留旧版本。切换时若读请求命中已变化版本，客户端应刷新。
5. 网关从服务端登录状态确定用户、角色、部门和当前语义，签发短时引擎身份。查询实例、属性与字段由平台限制。Rill 指标视图同时设置访问规则、部门行过滤和本次授权的字段清单。日期按北京时间自然日处理，以业务日期作为引擎日期键，起日包含、结束边界使用末日次日。分组最多取 501 组判断是否截断。总计、透视边际独立查询。
6. 调度进程通过 PostgreSQL 会话级咨询锁选主。源发布和投递采用数据库持久队列，启动时重置被中断的 building 或 running 状态。定期检查引擎实例、刷新与报表。每次读取和交付都检查授权版本。报表唯一键为报表、修订号、收件人、执行日。复核任务的验收、可选知识归档和审计在一个事务中完成。

## 智能看板

`POST /api/dashboards/design` 以请求中固定的来源、发布号和快照维表标记为边界，在模型调用前消解重名口径。模型只设计展示字段、指标、有限公式和图形，无法指定连接、角色、版本、编码翻译或无业务键关联。`POST /api/dashboards/run` 与 `POST /api/dashboards/export` 分别按查看和导出权限执行结构化计划。

`internal/analytics` 校验计划、对齐业务键并计算图表可用类型。`zh_link` 只接受平台为授权透视请求追加的部门字段声明。内部行数和部门键用于核对，普通查询不能直接访问。业务日期、部门、公共字段构成事实粒度。快照维表在授权范围内按部门和指定业务键验证属性唯一性。独立统计每个视图的合计，跨表差额和比率用有理数重算。关联返回第 10,000 组即终止，避免静默截断。

`/api/dashboards` 和 `/api/dashboards/:id` 管理个人定义。保存时复算，并校验身份、来源版本和并发修改序号。重新打开时只接受同一来源且发布定义完全一致的新快照。参见[智能看板的完整匹配规则](smart-dashboards.md)。

## 登录、知识与对话权限

- 本地口令使用 bcrypt。会话仅在浏览器 HttpOnly Cookie 中保存随机值，库中存摘要、用户版本和到期时间。生产 HTTPS 开启 Secure。使用浏览器会话的写请求（登录等公开入口除外）必须携带 `X-CSRF-Token`，Origin 须与配置源一致。开发者令牌、事件入口、签名中继与内嵌授权另有独立认证。用户状态变化后请求失效。
- 企业登录使用 [OIDC 授权码流程](https://openid.net/specs/openid-connect-core-1_0.html#CodeFlowAuth)、[go-oidc](https://pkg.go.dev/github.com/coreos/go-oidc/v3/oidc) 和 [OAuth 2.0 客户端](https://pkg.go.dev/golang.org/x/oauth2)。应用保留 5 分钟、与浏览器绑定的一次性 state，并核验 PKCE、nonce、发行者、受众和令牌时效。用预绑定的 issuer 和 sub 查找人员。重启会使正在进行的授权失效，重新发起即可。
- 数据库动态连接密码和引擎签名私钥分别用 AES-GCM 保护。动态凭据绑定别名、登录名和原始获批目标，变更地址须重新登记。原始数据、聊天与文档依赖部署侧的加密盘和访问控制。审计事件为业务记录，需要不可篡改存档时接入企业侧独立留存系统。
- 配置模型时使用[内网协议适配器](model-runtime.md)，向选定服务发送问题、当前日期、允许的指标与维度及有效的上一轮条件。模型计划采用严格 JSON 校验。网关绑定数据源和用户，提交给 Rill 计算。模型无数据库密码、SQL 权限、引擎令牌或自选身份能力。模型不通时明确报错，可继续用「数据探索」。
- WeKnora 按精确部门和角色映射 `X-API-Key` 与获批库清单，调用 `POST /api/v1/knowledge-search`，请求含 `query`、`knowledge_base_ids` 和 `match_count`。响应必须有 `success` 和 `data` 数组。条目按 `knowledge_base_id` 再过滤。若启用模型摘录，最多传六段获准文本，逐条核对引用序号与原文。检索凭据不用于写回。[Wiki 写回](wiki.md)采用独立的目标清单和审批。
- `internal/netpolicy` 在建立 TCP 连接时解析并检查目标地址，HTTP 客户端不使用系统代理、禁止自动跳转。出站限制、内部 DNS、证书、外部服务自身出口及日志同样需要现场治理，见[网络与部署](operations.md)。

## 授权与智能中心

- [权限与系统管理](access.md)使用 [Casbin v3](https://pkg.go.dev/github.com/casbin/casbin/v3) 和服务端权限目录。每次请求解析用户的有效角色，Vue 动态挂载页面。角色对指标、维度和操作的授权在查询计划中一起校验。
- [智能中心](assistants.md)用独立的 PostgreSQL 队列保存请求和审批。交互式请求中断后需要核对再提交。调用时重新取发起人与审批人的授权，检查员工、模型、技能、工具和数据版本。只读工具调用不经过模型。

- [多员工工作流](workflows.md)在 `internal/workflow` 校验依赖，在 PostgreSQL 保存版本和进度。只有未调用模型的只读问数和知识工作流节点允许在启动时恢复一次。人工审批、投递和收件人重算分别校验身份与版本。导出前再次比对查询与导出范围。
- [个人记忆与知识专题](knowledge.md)使用 `ai_memories` 和 `knowledge_briefs` 保存个人记录与版本引用。文档解析和报告生成见 `internal/office`。服务端在返回原文、重新生成文件或读取历史结果前校验业务权限。

## 1.4 的运行边界

| 责任 | 关键路径 | 处理方式 |
| --- | --- | --- |
| 工作空间 | `internal/store/spaces.go`、`internal/server/space_runtime.go` | 默认空间保留原表与 API。新增空间使用独立 PostgreSQL schema、连接池、调度上下文和 Rill 实例命名。按成员关系切换，禁用或撤权后刷新身份。 |
| 员工、技能与模型 | `internal/agent`、`internal/server` | 默认资源继承由管理员开启。五类模型协议按服务授权与额度路由。用量、价格和事件保留调用时记录。 |
| 执行与验收 | `internal/workflow`、`internal/planning`、`internal/rules` | 编排版本与事件幂等键在库中持久化。规划器从授权动作中选择，动作执行时重验。团队、目标、规划共用任务和证据记录。 |
| 资料与成品 | `internal/wiki`、`internal/office`、`internal/editorial` | 来源按修订和当前权限复查。导出使用自己的结果。内刊发布受双人复核和排期检查约束。 |
| 内网集成 | `internal/dispatch`、`internal/channels`、`sdk/relay`、`web/public/zh-chat.js` | 通知按事件键去重并重试，私聊需个人配对。嵌入使用独立窗口和短期授权，不向门户暴露主站会话。 |
| 受控扩展 | `internal/extensions`、`sdk/plugin`、`cmd/acpbridge` | WASI 扩展按摘要加载。原生 ACP 需要额外部署无网络的桥接进程。参考[扩展部署](extensions.md)。 |
| 观测和启用范围 | `internal/telemetry`、`internal/server` | 追踪仅按显式配置发送到受控端点，遵守[网络模式](public-network.md)。灰度范围与现有角色权限取交集。 |
| 客户端 | `web/src/appearance.ts`、`cmd/desktop`、`desktop/app` | 浏览器本地记录主题与语言。Windows、macOS 和 Linux [桌面客户端](desktop.md)可连接中心服务或启用隔离的本机后端。 |
| 自主协作 | `internal/server/team_orchestration.go`、`scripts/tool-worker` | 主管提出岗位、派工和简报，服务端核验权限与预算。需要操作外部资源时，独立执行器按批准的参数执行，任务板记录证据和复核结论。 |
| 合成演示 | `cmd/codexdemo`、`scripts/codex-demo` | [GPT 演示](codex-demo.md)使用独立的 Compose 项目。宿主机上的 Codex CLI 使用已登录账号调用云端，容器只持有配对凭据。 |

[1.4 功能与验证入口](1.4.md)列出更新范围、外部依赖和受限操作。

## 接口与调试

前端使用同源 `/api`。用 `GET /api/info` 读取站点能力，`POST /api/login` 和 `GET /api/me` 返回当前身份及 CSRF 值。请求为 JSON，除 CSV 导出等特殊响应外，成功返回业务对象，失败返回 `error` 和 `requestId`。同一个请求编号还在响应头 `X-Request-ID` 中。不要把口令、令牌、连接串或敏感问题写到日志中。

| 业务 | 主要请求，省略 /api 前缀 |
| --- | --- |
| 授权与组织 | 详见[权限与系统管理](access.md)，策略与 Casbin 入口在 `internal/access`，查询范围绑定在 `internal/core/access.go` |
| 登录与管理 | `POST /login`、`POST /logout`、`POST /password`、`POST /sso/start`、`GET /sso/callback`、`GET/POST /users`、`PUT /users/:id` |
| 连接与发布 | `GET/POST /connections`、`PUT /connections/:id`、`POST /sources/preview`、`GET/POST /sources`、`GET /sources/:id`、`PUT /sources/:id/draft`、`POST /sources/:id/publish`、`GET /releases/:id` |
| 刷新与回退 | `POST /sources/:id/refresh`、`PUT /sources/:id/schedule`、`POST /sources/:id/rollback` |
| 对话与探索 | `POST /ask`、`GET /chats`、`GET/DELETE /chats/:id`、`POST /query`、`POST /pivot`、`GET/POST /cards` |
| 报表 | `GET/POST /reports`、`PUT /reports/:id`、`POST /reports/:id/run`、`GET /deliveries`、`GET /deliveries/:id`、`POST /deliveries/:id/retry` |
| 知识与任务 | `GET/POST /documents`、`PUT/DELETE /documents/:id`、`POST /search`、`GET/POST /tasks`、`POST /tasks/:id/query`、`POST /tasks/:id/transition` |
| 智能任务 | `/ai/agents`、`/ai/teams`、`/ai/goals`、`/ai/plans`、`/ai/triggers`、`/ai/flows` |
| 内容与服务 | `/ai/content`、`/ai/media`、`/ai/channels`、`/ai/embeds`、`/developer` |
| 空间 | `/workspaces` 管理成员。子空间业务使用 `/w/{空间编号}` 作为业务路径前缀 |
| 运行与审计 | `GET /operations`、`GET /events`、独立的 `/livez` 和 `/readyz` |

试查示例适用于将样例 CSV 收入指标编码设为 `income`、城市维度为 `c2` 的实例。先从 `GET /api/sources` 获取授权目录，再替换实际 `sourceId` 和 `version`。问数使用 `POST /api/ask`，新会话传 `sourceId` 与 `question`，追问另带 `conversationId`。

```json
{
  "sourceId": 1,
  "version": 1,
  "metrics": ["income"],
  "group": "c2",
  "from": "2026-06-01",
  "to": "2026-06-03",
  "filterBy": "",
  "filterValue": ""
}
```

查询并行上限 16，额外排队最多 64，排队超过 4 秒返回 429。单账号每分钟最多 100 次普通查询、40 次透视、25 次问数。按请求类别区分计数。客户端遇到 409 应重载版本，遇到 429 退避。对于不可重放的变更先查询当前状态。

## 源码构建和测试

下面的命令用于独立开发机。在 Git 仓库根目录或解压 `source.zip` 后的 `zhiheng/` 目录中运行。本次构建使用 Go 1.27.4、Node.js 26.13.1、npm 11.20.0、Python 3.13。Go 模块声明最低版本 1.26。另需 Make、curl、unzip、OpenSSL、可用的 C 工具链（竞态测试）、Docker Buildx、Compose v2。Playwright 可用 `ZH_CHROME` 指向本机 Chrome，或在开发环境预装 Chromium。

```sh
make deps
make test
make ui
sh scripts/images.sh amd64 app
make qa-check
make upgrade-test
make qa-stop
```

- 以上步骤假定已有固定版本的平台数据库与引擎镜像。首次准备时在独立构建机用 `make images`，另行准备数据库联测镜像 `mysql:8`、`mariadb:11.4`、`clickhouse/clickhouse-server:25.8-alpine`。升级复验另需 1.0.0、1.1.0、1.2.0、1.3.0 四个旧版应用镜像。运行 `make qa-check` 只使用本地镜像，不执行发版。建议在全新的独立源码副本运行，避免之前的测试账号、已发布快照与调度干扰结果。
- `make deps`、`make images` 在有依赖镜像源的构建区准备 Go、npm、基础镜像及 Rill 发布文件。脚本校验 Rill 的压缩包和二进制摘要，PG 与应用基础镜像采用固定摘要。`make ui` 将静态资源构建到 `internal/ui/assets`，Go 程序嵌入这些文件。单独修改 Vue 时可在 `web` 执行 `npm run dev`，代理匹配本机 8714 的开发实例，切勿对接生产。
- 日常前端和 Go 迭代可用 `make ui`、`sh scripts/images.sh amd64 app`、`make preview`。已安装本地 PostgreSQL、Rill 镜像时只更新预览应用。预览独立使用 8725 和 172.29.221.0/24。停止用 `make preview-stop`。无需运行发布脚本。
- 根目录的 `compose.yaml` 是模板，保留早期安装使用的回退标签。预览、验收及发行物用 `scripts/dist_config.py` 生成固定的 amd64 镜像配置。直接从全新源码运行 `sh scripts/init.sh production` 则为新目录写入独立的项目名和三个匹配版本的镜像变量，需先 `make images`。请检查端口、子网和入口地址，按运维手册配置后再启动。已有目录的配置受保护，更新源码不会修改现有实例或自动执行数据库迁移。
- `make upgrade-test` 使用原版和新版镜像在 8723、8724 验证迁移和恢复，占用 172.29.226.0/24 与 172.29.225.0/24。迁移 007、008 为组织、授权和变更历史，009、010 为智能中心及只读工具。011 至 014 分别增加多技能与用量、工作流、个人记忆与知识专题、模型输出额度预留。015 至 033 覆盖空间隔离、工作流、会话、内刊及嵌入授权。034 至 062 见[功能清单](1.4.md)。运行升级测试时，请为 GPT 演示选择其他端口。
- `make qa` 使用独立的合成演示实例 8714。回归脚本会写入样例、切换权限、重启该实例的引擎。首次在新目录启动，保持测试当天的北京日期一致。`make qa-stop` 保留测试卷。跨日需用独立的干净源码目录重新初始化，以免演示日期过期。其他临时测试分别使用 8716（协议）、8717（数据库）、8718（恢复）、8719 和 8729（扩展和门户）。只在发布复验时使用 8715。确认端口和 `172.29.218.0/24`、`172.29.219.0/24`、`172.29.230.0/24` 至 `172.29.233.0/24` 可用。
- `make qa-check` 在独立实例先跑合成负载与协议，再做业务、权限、智能模块、浏览器和备份恢复。各项命令见 `make help`，单项复测时避免共享账号的分钟配额影响测量。基准运行前确保没有其他访问，距上一组问数至少 60 秒。切勿用生产服务地址执行这些脚本。
- `make qa-check` 也包含两项可独立执行的测试。`make analytics-test` 在真实 Rill 上验证多来源并发、500 组边界、历史补查和延迟派单。`make migration-test` 从迁移 014、033、064 的历史结构启动当前应用，核对数据、默认值与重启结果。两者分别使用临时实例 8735 和 8734，预留 `172.29.212.0/24` 和 `172.29.213.0/24`。经营分析响应的 `Server-Timing` 头以毫秒分别统计排队、Rill 取数、结果合并和模型调用，包含历史补查，不含业务内容。各项不涵盖授权、诊断和网络传输，总和可能小于端到端耗时。结构测试只验证数据库升级，旧应用行为与回退仍需 `make upgrade-test`。
- 需要独立阅读器验证时，使用已准备 `openpyxl==3.1.5` 和 `python-pptx==1.0.2` 的 Python 环境，在 `make browser` 之后执行 `make office-test`。脚本只从合成环境读取已完成的周报，在内存检查 Excel 的渠道数值、合计与单元格类型，并另存回读 PowerPoint。Word 检查 Open XML 内容，macOS 另用系统 textutil 解读。该项可选，应用本身不依赖上述工具。
- 日常独立复验可执行 `make verify-dev`。它把源码清单复制到全新临时目录，仅从 Go 模块缓存及 npm 11 缓存中读取已锁定依赖，构建前端，执行 `make test`，编译 Linux amd64 应用并输出 SHA-256。检查后清理临时副本。命令不调用 Docker、不读取部署凭证、不写项目的 node_modules、不生成发行包。npm 缓存可来自 `npm_config_cache`、项目 `.local/cache/npm` 或 `~/.npm`，可按锁文件组合，缺少必需依赖会停止。应用摘要需在相同工具链下比较。
- `make release` 生成单个 Linux amd64 离线包和外部校验文件。`make smoke-release` 从包全新搭建临时生产实例。`make verify-source` 在原构建机用相同工具链和缓存重新解出源码、离线安装依赖、构建并比对应用摘要，需要原构建机已有的 npm、Go 缓存与固定 Rill 文件。独立重建时使用相同版本和构建参数，未提供第三方依赖的离线开发镜像。
- 依赖以 `go.sum` 和 `web/package-lock.json` 为准，静态检查使用 [ESLint 10](https://eslint.org/docs/latest/use/migrate-to-10.0.0)。`js-beautify` 的测试依赖 `glob` 在开发锁文件中固定为 15.0.9。运行镜像不包含 Node 和测试工具。`notices/` 记录应用和引擎模块、前端及主要依赖许可，`manifest.json` 记录镜像与二进制摘要。

## 数据库演进

`internal/store/migrations` 由 Go 嵌入并按序执行。启动时使用 PostgreSQL 事务咨询锁串行化，`schema_versions` 记录文件名和 SHA-256。已应用文件被改写或数据库迁移数超过程序版本时拒绝继续。已有迁移保持不变，新增迁移使用新序号。后续迁移设置本地锁超时。变更前在有数据副本检查锁、运行时长、空值、默认值和历史权限，做可恢复备份并演练回退。引擎语义回退与数据库灾备是两条独立路径，数据库升级回退按[运维手册](operations.md)进行。
