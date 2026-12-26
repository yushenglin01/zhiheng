# 知衡 · ZhiHeng 企业数据工作台

Go + Vue 3 的企业数据平台。默认使用内网模式，生产环境可[开启公网 HTTPS 访问](docs/public-network.md)。管理员配置 PostgreSQL、MySQL、MariaDB、ClickHouse 只读数据源或上传 CSV，定义日期、部门、指标和维度。发布后，平台生成 Rill 项目，用独立的 Rill Runtime 检查候选版本，验证成功后切换在线版本。问数、透视分析和自动报表都使用这套语义和权限。

**源码版 1.4.0 · 单机 Docker Compose · Linux amd64**。在同一个平台管理多工作空间、角色和数据授权，使用数字员工、知识 Wiki、协作团队和自动工作流。可用[一句话生成报表流程](docs/workflows.md)，按收件人权限重算。周报和获准的对话回答可导出 PDF、Word、Excel 和 PowerPoint。内容工作室支持双人复核后定时发布内刊。本仓库提供源码、演示数据和验收脚本。构建依赖、镜像、服务密钥、业务数据和离线安装包另行准备。

[智能报表](#智能报表) · [从源码启动](#从源码启动) · [1.4 功能与边界](docs/1.4.md) · [授权设置](docs/access.md) · [环境与测试](docs/architecture.md) · [验收记录](docs/acceptance.md)

当前源码可选配[网页会话、跨站提交、项目沙箱、离线依赖和 ClawHub 脚本](docs/action-tools.md)。工具默认关闭，启用后仍由另一人逐次审批。第三方技能安装后默认停用。在「数字员工 → [记忆与技能](docs/memory.md#自动调用与个人技能)」可按账号开启分层记忆和跨会话学习。

在「协作团队 → [一句话组队](docs/teams.md#一句话组队)」输入一个目标，选用已登记的文本模型。主管创建专业岗位，根据每轮结果选择成员和工具参数，独立复核通过后可下载成品。也可保留原有团队手工派发任务。

## 智能报表

管理员接入只读数据源，核对并发布业务口径。业务人员可以用日常说法生成报表、关联多张表，再从异常指标追到具体分组和跟进任务。模型负责建议口径、规划报表和解读证据。Rill 在授权快照上取数，平台核对关联、计算贡献并回测预测。

| 阶段 | 操作入口 | 可以完成的工作 |
| --- | --- | --- |
| [P0 · 接入与建模](docs/smart-reports.md) | 数据源 → 指标模型 → 自动报表 | 浏览 MySQL、MariaDB、PostgreSQL、ClickHouse 的表与字段，或上传 CSV。用 AI 建议日期、粒度、单位和指标别名。确认口径后发布，一句话生成单表报表，用历史 CSV 或 Excel 对账。 |
| [P1 · 多表与跨库分析](docs/smart-dashboards.md) | 我的看板 → 智能看板 | 选择 1 至 4 个已发布来源，核对关联键、编码和维表。各业务表先汇总再对齐，避免多对多连接重复计算金额。支持环比、联动筛选和 Excel 导出。 |
| [P2 · 经营分析与跟进](docs/operating-insights.md) | 已保存的智能看板 → 经营分析 | 拆解异常，核查模型引用的分组，查看未来 1 至 7 天的预测与回测。试算后可启用巡检，在收件箱查看提醒，按负责人权限派发、复核和验收站内任务。 |

### 用投放报表试一次

分别发布广告消耗、支付成功流水和退款金额，确认三张表使用相同的业务日期、部门及金额单位。选中来源后，在「智能看板」输入下面的问题。请按实际数据调整日期，确保本期和前七天都在各表共同覆盖的区间内。

> 生成 2026 年 12 月 19 日至 25 日的投放看板，按渠道和游戏展示消耗、支付成功流水、退款、净收入和投放回报率。净收入用流水减退款，回报率用流水除以消耗。附每日趋势，与前七天比较。

在[三库合成示例](docs/operating-insights.md#怎样看归因)中，两个渠道的回报率各提升了 10 个百分点，整体却从 136% 降到 111%。切到「变化归因 → 渠道」可以看到，消耗结构变化拉低了 35 个百分点。再切到「游戏」点开分组，核对每款游戏的渠道占比与回报率。

**模型与数据范围**　企业数据使用组织批准的模型。用个人 Codex 账号进行[云端 GPT 验收](docs/codex-demo.md#云端-gpt-报表验收)时，仅使用独立演示实例和合成数据，会消耗账号额度。在「模型解读」中可先展开查看将发送的汇总证据和分组名。后台巡检不调用模型，默认只提醒本人。

**已有实例升级**　先按[运维手册](docs/operations.md)备份全部空间并验证恢复。迁移 063、064 分别增加个人智能看板和巡检跟进记录。首次启动需要重建已有发布的 Rill 项目，升级后请复核原报表和部门权限。

## 从源码启动

在独立构建机准备 Go 1.26 或更高版本、Node.js 与 npm、Python 3.11 或更高版本、Make、curl、unzip、OpenSSL、C 工具链、Docker Compose v2 和 Buildx。测试所用版本和额外依赖见[构建说明](docs/architecture.md#源码构建和测试)。以下步骤使用干净目录和合成数据，首次构建需要依赖源或预置缓存。

```sh
git clone https://github.com/yushenglin01/zhiheng.git
cd zhiheng
make deps
make test
make images
make preview
```

打开 [http://localhost:8725](http://localhost:8725)。`make images` 生成应用、Rill 和 PostgreSQL 三个本地镜像，开发预览无需打包。构建环境和业务网络应分开。内网部署时由组织在构建区核验依赖，通过受控渠道导入。模型、知识、消息、身份及遥测服务均可选，由运维登记。

## 部署到外网服务器

在 Linux amd64 上使用独立的生产安装。首次初始化用 `sh scripts/init.sh production`，已有生产环境直接编辑安装目录的 `.env`。设置 `ZH_NETWORK_MODE=public`，将 `ZH_PUBLIC_URL` 设为使用完整域名或公网 IP 的 HTTPS 根地址，保留 `ZH_BIND=127.0.0.1`。按[公网部署说明](docs/public-network.md)配置同机 HTTPS 代理，再运行 `sh scripts/start.sh`。切回内网用 `ZH_NETWORK_MODE=intranet`。请勿将免密预览转发到公网。

## 查看独立预览

在已有本地镜像的开发机执行 `make preview`，打开[周报工作流](http://localhost:8725/workflows)、[知识专题](http://localhost:8725/knowledge?tab=briefs)、[角色管理](http://localhost:8725/roles)、[用户管理](http://localhost:8725/people)或[数字员工](http://localhost:8725/agents)。演示默认以管理员进入，数据为合成样例。请使用链接中的 localhost，避免与原 127.0.0.1 的会话混用。预览只允许本机访问，不能导入真实数据。

预览使用 Compose 项目 `zhiheng-preview-140`、独立卷和 `.local/preview-1.4.0`。执行 `make preview-stop` 停止预览并保留数据。预览不使用根目录的运行配置或原有部署数据。仅启动预览不会导出离线包。

### 使用云端 GPT 和桌面客户端

在已准备好项目镜像、已用 ChatGPT 登录 Codex CLI 的开发机，可以单独启动[合成数据 GPT 预览](docs/codex-demo.md)。运行 `make codex-demo` 后，打开[协作团队](http://localhost:8722/teams)或[智能看板](http://localhost:8722/cards?tab=smart)。选择云端 GPT 会消耗当前账号额度。模型可按任务接收演示指令、字段资料、报表问题或汇总证据，请勿使用真实数据。

[桌面客户端 1.4.1](docs/desktop.md)提供 Windows x64、macOS Apple 芯片、macOS Intel 安装包及 Linux amd64 入口。准备前端依赖后，在 Mac 执行 `make desktop-deps` 和 `make desktop-all`，产物在 `artifacts/desktop`。填写现有服务地址即可进入团队协作。已安装 1.4.0 的用户连接公网 HTTPS 平台前，请先升级客户端。

### 试用路线

| 想验证的工作 | 可以这样试 |
| --- | --- |
| 取数和授权 | 在[智能问数](http://localhost:8725/ask)查看近 7 天消耗，再切换华东成员核对统计范围。在[数据权限](http://localhost:8725/policies)试算字段与行范围。 |
| 智能报表 | 配置获准模型后，在[一句话生成报表](http://localhost:8725/reports?tab=compose)选择数据源并填入示例。也可在[智能看板](http://localhost:8725/cards?tab=smart)手动配置，保存后打开经营分析，试算预警并查看[收件箱](http://localhost:8725/reports?tab=inbox)。 |
| 自动周报 | 在[工作流](http://localhost:8725/workflows)使用周报模板，查看数据版本、引用与下载。加入收件人后需另一位用户批准。 |
| 员工与多人任务 | 从[数字员工](http://localhost:8725/agents)进入对话，或设置[协作团队](http://localhost:8725/teams)、[持续目标](http://localhost:8725/goals)与[自主规划](http://localhost:8725/plans)。 |
| 知识与内刊 | 在[知识 Wiki](http://localhost:8725/knowledge?tab=wiki)整理有权阅读的资料，进入[内容工作室](http://localhost:8725/content)撰写图文或卡片。 |
| 内网接入 | 查看[开发者中心](http://localhost:8725/developer)、[消息渠道](http://localhost:8725/channels)与[嵌入授权](http://localhost:8725/embeds)。预览不预置企业服务密钥。 |

已验证范围、部署依赖和现场检查见[验收清单](docs/acceptance.md)。已准备构建缓存的开发机可用 `make verify-dev` 在临时目录重新编译和测试应用。该命令不启动容器或生成离线包。

![知衡经营概览，合成游戏投放数据](docs/screens/overview.png)

[英文深色界面](docs/screens/overview-dark.png) · [角色授权](docs/screens/roles.png) · [智能问数](docs/screens/ask.png) · [透视分析](docs/screens/pivot.png) · [个人看板](docs/screens/board.png) · [手机预览](docs/screens/mobile.png) · [内容工作室](docs/screens/content.png) · [周报结果](docs/screens/weekly.png)

## 正式发版后的内网安装

以下命令仅用于已经单独生成并交付的对应版本离线包。请先通过可信渠道独立核对外层 SHA-256。目标机事先安装 Linux x86_64、Docker Engine、Docker Compose v2、OpenSSL、tar、gzip 和基础命令行工具。以下命令在与压缩包同级的目录执行。

```sh
sha256sum -c SHA256SUMS
tar -xzf zhiheng-1.4.0-linux-amd64.tar.gz
cd zhiheng-1.4.0-linux-amd64
sh scripts/install.sh production
sh scripts/status.sh
```

默认入口为 [http://127.0.0.1:8710](http://127.0.0.1:8710)，仅限服务器本机。首次使用账号 `admin` 和当前安装目录下 `.env` 中随机生成的 `ZH_ADMIN_PASSWORD`，核对站点名称和管理员显示名，按提示设置新口令并重新登录。请以受控方式读取初始凭据，不要把配置贴到聊天、工单或日志。需要企业域名、私有 CA 或自定义端口时，使用[分步安装](docs/operations.md)后再开放访问。

生产新库没有演示数据。如需在隔离机器体验，请在另一份干净解压目录执行 `sh scripts/install.sh demo`。演示账号可免密切换，只能在受信任的单机上使用，切勿放入真实数据。不能通过修改模式把演示库转换为生产库。

## 从首个数据源开始

1. 管理员进入「数据源」，导入 `deploy/sample.csv`，预览日期、部门、城市、收入、成本和订单列。
2. 在「指标模型」指定日期列和部门列，创建收入求和指标与城市维度。将收入和城市设为全部成员可见，数据源开放给这两个部门，保存草稿并发布。成功后确认生效版本。
3. 在「数据探索」选 2026-06-01 至 2026-06-03，按城市汇总收入。管理员应看到 9,250.75，华东运营成员应看到 5,400.50，华南运营成员应看到 3,850.25。
4. 在「智能问数」询问数据或检索可读文档。从有效查询创建报表，选择接收人、统计天数和北京时间。自动报表要求昨天已有数据，固定样例只适合历史查询。

## 交付文档

- [权限与系统管理](docs/access.md)介绍多角色、动态菜单、按钮授权、数据范围、试算、撤权和变更记录。
- [智能中心](docs/assistants.md)介绍数字员工、模型、技能和审批。另见[联网工具和脚本沙箱](docs/action-tools.md)。
- [周报工作流](docs/workflows.md)介绍草稿生成、定时触发、审批、站内分发及 PDF、Word、Excel 和 PowerPoint 下载。
- [知识专题与个人记忆](docs/knowledge.md)介绍 Word 导入、多文档原文关联、内网检索和个人偏好。
- [产品用法与权限](docs/guide.md)涵盖接入、问数、指标、透视、任务审批和报表投递。
- [智能报表建模](docs/smart-reports.md)和[多表智能看板](docs/smart-dashboards.md)介绍从发布指标到跨 MySQL、PostgreSQL、ClickHouse 和 CSV 分析、联动筛选与导出 Excel。
- [经营分析与自动跟进](docs/operating-insights.md)介绍如何分解异常、查看滚动预测和模型简报、设置站内巡检，以及按负责人权限复核和验收任务。
- [内网部署与灾备](docs/operations.md)涵盖网络边界、凭据、配置、备份、恢复、升级和故障排查。
- [技术设计与开发](docs/architecture.md)涵盖数据流、Rill 集成、关键接口、开发与复测。
- [验收记录及上线清单](docs/acceptance.md)区分已测能力、测试环境和客户现场验收范围。

### 按模块查阅

| 模块 | 使用与配置 |
| --- | --- |
| 数据与空间 | [多工作空间](docs/workspaces.md) · [业务数据库](docs/connectors.md) · [开发者授权与通知](docs/developer.md) |
| 数字员工 | [岗位库与技能市场](docs/employee-library.md) · [多轮会话与附件](docs/threads.md) · [记忆归纳](docs/memory.md) · [模型、费用与回放](docs/model-runtime.md) |
| 业务编排 | [团队](docs/teams.md) · [持续目标](docs/goals.md) · [自主规划](docs/plans.md) · [触发器](docs/triggers.md) |
| 知识与创作 | [知识 Wiki 与写回](docs/wiki.md) · [多媒体](docs/media.md) · [内容工作室](docs/content.md) |
| 工具与集成 | [MCP 工具](docs/approved-tools.md) · [ACP、插件与沙箱](docs/extensions.md) · [私聊渠道](docs/channels.md) · [嵌入组件](docs/embedding.md) · [桌面客户端](docs/desktop.md) |

## 版本范围

内置中文规则问数、本地文档检索、按角色和部门授权、任务审批与站内报表。可连接内网兼容模型、WeKnora 检索接口和 OIDC 身份服务。包内没有第三方模型权重或企业身份数据。使用独立的 Rill 核心引擎和自研 Vue 页面，当前覆盖常用指标、趋势、分组、筛选和透视。未提供 Rill Cloud、完整 Canvas 编辑器、外部邮件投递、多节点高可用或任意 SQL 执行。

企业微信、钉钉与飞书可用长连接或内网中继，内容工作室在站内刊发。公网模式允许平台直连已登记的 HTTPS 服务。独立执行器有自己的网络策略。Windows、macOS 和 Linux 桌面端支持远程平台、本机后端和可选的签名内网更新。

每个数据源采用有界快照，UTF-8 CSV 上限为 16 MiB、15 万行、80 列，数据库抽取也遵守这组限制。大表请先建立受限的业务汇总视图。容量、响应时间和恢复时间需要用目标机器及业务数据测量。

## 后续开发

执行 `make help` 查看命令。已准备数据库、引擎镜像时，可以依次执行 `make ui`、`sh scripts/images.sh amd64 app`、`make preview`，只更新预览应用。更换依赖后需重新执行 `make deps`。已有业务实例请先按[运维手册](docs/operations.md)完成备份与独立恢复演练，再安排迁移。
