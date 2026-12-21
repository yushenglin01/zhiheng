# 内网业务数据连接

平台元数据库仍为 PostgreSQL。CSV 上传与现有 PostgreSQL 配置保持兼容。新增 MySQL、MariaDB、ClickHouse 只读数据源均沿用平台快照、Rill 发布、授权、回滚与刷新。旧 PostgreSQL 目标不需要增加 engine 属性，已有连接的目标摘要不会改变。

## 登记

运维在 services.json 中使用 databaseTargets 声明内网白名单。不要与已有 postgresTargets 重名。以下配置默认校验证书和主机名。

~~~json
{
  "databaseTargets": {
    "orders": {"engine":"mysql","host":"mysql.intra","port":3306,"database":"orders"},
    "finance": {"engine":"mariadb","host":"maria.intra","port":3306,"database":"finance"},
    "traffic": {"engine":"clickhouse","host":"ch.intra","port":8443,"database":"analytics"}
  }
}
~~~

由有权限的管理员在数据源的连接管理中登记只读账号与密码。凭证加密存储并绑定目标和账号。目标改变时，原连接不再有效。allowPlaintext 仅供隔离测试，生产环境请使用企业可信证书链。

| 类型 | 最小化授权和约束 |
|---|---|
| PostgreSQL | 仅批准的业务视图与 schema。由平台启动只读事务并检查高危内置角色。 |
| MySQL、MariaDB | 使用独立账号，直接向批准库中的表或视图授予 SELECT。平台检查授权列表，拒绝全局读写权限、授权转交或间接角色。连接时设置东八区，显式开启只读事务。 |
| ClickHouse | 使用 HTTP 接口对应的 HTTPS 端口。专用账号在服务端设置 readonly=1，并仅允许读取批准的业务表。按组织负载策略限制会话时间、扫描量和内存。 |

## 读取和发布

选择类型后只能看到对应的有效连接。新增引擎的库名由目标锁定，表名和列名支持字母、汉字、数字和下划线，不能以数字开头。复杂表达式请在上游受控视图中定义，不接收自由 SQL。时间字段建议使用日期或已经标准化的东八区时间。ClickHouse 复杂类型应先展开成标量。

每次读取不超过 16 MiB、15 万行、80 列，超限中止。预览后保存将重新读取。配置指标并发布后才切换到新版本。默认不定时刷新，发布后可以按 15 至 10080 分钟配置。停用连接只阻止继续取数，存量快照仍按原权限提供查询。撤销已发布数据的访问需同时收紧平台角色或指标权限。

## 验收

make database-test 使用本机已准备的 mysql:8、mariadb:11.4 和 clickhouse/clickhouse-server:25.8-alpine 镜像。测试为每种引擎启动单独的合成业务库，不向宿主机发布数据库端口。它验证高权限拒绝、中文与逗号字段、四位小数、Rill 部门隔离、刷新和停用。测试使用受控明文连接，不代替企业证书验收。测试镜像不作为运行依赖交付。
