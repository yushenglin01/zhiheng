# 知衡 · ZhiHeng

知衡是一款可私有部署的企业数据工作台。数据团队统一管理指标口径和访问权限，业务人员用自然语言生成报表、分析异常，并将问题分派给负责人跟进。

[使用指南](docs/guide.md) · [技术架构](#技术架构) · [从源码启动](#从源码启动) · [部署与升级](docs/operations.md) · [桌面客户端](docs/desktop.md)

## 核心功能

- **[数据接入](docs/connectors.md)**　以只读方式接入 MySQL、MariaDB、PostgreSQL、ClickHouse，或导入 CSV。AI 可建议指标口径，由管理员确认后发布。
- <a name="智能报表"></a>**[智能报表](docs/smart-reports.md)**　用一句话生成报表并与历史数据对账。[跨库看板](docs/smart-dashboards.md)支持联动筛选、环比分析和 Excel 导出。
- **[经营分析](docs/operating-insights.md)**　按维度拆解指标变化，结合短期预测触发预警，跟踪任务的派发、复核与验收。
- **[团队协作](docs/teams.md)**　按目标组建数字员工团队，检索[企业知识库](docs/wiki.md)、分工执行任务并复核交付物。

## 技术架构

服务端默认运行在内网，通过 Docker Compose 在单台 Linux amd64 主机上部署应用、数据库和分析引擎三个容器。浏览器和桌面客户端共用同一套接口。

![知衡技术架构图。客户端和业务数据源接入 Go 应用，应用读写 PostgreSQL，通过 Rill 和 DuckDB 计算指标，并可调用大模型。](docs/architecture.png)

| 组件 | 技术栈 | 职责 |
| --- | --- | --- |
| 前端 | Vue 3、TypeScript、Pinia、Vite | 提供报表、看板和协作界面，构建后嵌入 Go 应用 |
| 应用服务 `app` | Go、Gin、Casbin | 校验权限，发布指标，调用模型并调度任务 |
| 平台数据库 `db` | PostgreSQL | 保存数据快照、指标版本、权限配置和任务记录 |
| 分析引擎 `rill` | Rill Runtime、DuckDB | 按已发布的指标定义和用户权限查询快照 |

跨库查询时，Rill 先对各数据源分别汇总，Go 服务再按业务键对齐结果，避免直接关联明细导致金额重复。可选的大模型负责理解问题、规划查询和解读结果。

## 从源码启动

先按[构建说明](docs/architecture.md#源码构建和测试)准备 Go、Node.js、Python、Docker Compose 和构建工具。

```sh
git clone https://github.com/yushenglin01/zhiheng.git
cd zhiheng
make deps
make images
make preview
```

打开 [localhost:8725](http://localhost:8725) 查看本机预览。运行 `make preview-stop` 停止服务并保留预览数据。预览使用合成数据，支持免密登录，请勿接入真实业务数据或对公网开放。

[详细架构](docs/architecture.md) · [数据权限](docs/access.md) · [公网 HTTPS 部署](docs/public-network.md) · [云端 GPT 验收](docs/codex-demo.md) · [全部文档](docs/)
