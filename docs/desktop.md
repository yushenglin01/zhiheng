# Linux amd64 桌面端

适合使用统一内网平台的 Linux 图形终端。知衡桌面程序是 Go 编写的当前用户安装器和启动器，调用组织维护的 Chromium、Chrome 或 Edge 以应用窗口运行。菜单中有知衡首页、智能问数和数字员工三个入口。默认连接统一内网服务器，也可按需启用内置的 Go 后端。两个模式独立保存登录会话。本地后端依赖终端上单独部署的 PostgreSQL 和 Rill，不复制中心平台的数据。

## 安装

在源码根目录运行 `make desktop`，只编译 `bin/linux_amd64/zhiheng-desktop`。可在构建机完成并按企业流程校验后分发这一个文件，终端无需 Go。生产平台需有受信任的 HTTPS 证书，域名应只解析到内网 IP。只允许本机回环地址使用 HTTP。不要把密码、令牌、路径或查询参数放入地址。

在终端以普通用户运行以下命令。示例根地址需替换为组织实际内网地址。

```sh
./zhiheng-desktop --install https://zh.intra.example
./zhiheng-desktop --check
```

随后在应用菜单搜索「知衡」。也可从终端执行 `./zhiheng-desktop --page ask` 或 `./zhiheng-desktop --page agents`。`--check` 会检查安装记录、程序与图标摘要、浏览器、DNS 和 `/readyz`。终端须安装可用的浏览器和企业 CA。如菜单启动失败，可在终端运行程序查看诊断，有 Zenity 时可显示错误对话框。

## 本机模式

1. 在本机 PostgreSQL 建立专用的普通登录角色和同名数据库 `zhiheng_desktop`，授予该库的建表与建模式权限。启用密码认证并仅监听回环地址。禁止指向中心平台或现用 Compose 数据库。
2. 单独运行与平台相同版本的 Rill。按 `compose.yaml` 的参数启用身份验证，把签发方设置为 `http://127.0.0.1:18772`，受众设为 `http://127.0.0.1:18773`。按本机配置调整 HTTP、gRPC 端口和数据目录。只允许引擎访问回环的签发方和快照接口，用终端防火墙阻断来自外部的连接。让引擎按相同绝对路径只读访问 `local-projects`。引擎依赖后端的密钥发现接口，首次启动时请确认二者能互相访问。
3. 将配置目录 `$XDG_STATE_HOME/zhiheng-desktop` 设为 `0700`，未设置环境变量时使用 `~/.local/state/zhiheng-desktop`。在其中创建本人独占的 `local.json` 并设为 `0600`。示例中的三项秘密必须分别替换。数据库密码至少 16 字节，初始管理员密码 14 至 72 字节，独立平台密钥至少 48 字节。不要把这些文件提交到 Git。

```json
{
  "publicPort": 18771,
  "privatePort": 18772,
  "databasePort": 15432,
  "runtimePort": 18773,
  "databasePassword": "",
  "adminPassword": "",
  "secret": "",
  "services": {}
}
```

4. 已安装远程地址的终端执行 `zhiheng-desktop --mode local --check`，验证后会记住模式，检查结束释放监听端口。随后从菜单启动或执行 `zhiheng-desktop --mode local --page ask`。只装本地模式时可以先执行 `./zhiheng-desktop --install local`。需要转回远程时，确认已通过 `--install` 登记远端 HTTPS 地址，再执行 `zhiheng-desktop --mode remote --check`。模式切换不做数据迁移或账号同步。
5. 本机后端随窗口启动，窗口进程退出时停止。首次启动会升级专用数据库结构并初始化账号。请按服务端要求保护配置、备份数据库和密钥。多个本机进程抢占同一端口时会拒绝后启动的进程，避免误连。仅回环 HTTP 不提供生产 OIDC，统一登录请使用远程模式。

## 内网签名更新

默认不检查更新。管理员在受信任构建机上按同一源码版本运行 `make desktop`，复核二进制和版本号后，在签发机运行 `go run ./cmd/desktopfeed /受保护目录/签名私钥.pem bin/linux_amd64/zhiheng-desktop > release.json`。私钥须为只允许本人读取的 Ed25519 PKCS#8 PEM，始终留在签发机。工具将版本和公钥输出到标准错误。经可信配置渠道下发公钥。

在固定的内网 HTTPS 原点依次发布 `/desktop/linux-amd64/版本号/zhiheng-desktop` 和 `/desktop/linux-amd64/release.json`。在同一用户配置目录创建权限 `0600` 的 `updates.json`。

```json
{"origin":"https://updates.intra.example","publicKey":"替换为可信公钥的标准 Base64","automatic":false}
```

`--check-updates` 仅查看签名清单，`--update` 安装较新版本。将 `automatic` 设为 `true` 后，每次正常启动检查并安装，下次启动生效。禁止重定向，校验目标、证书、签名、版本、长度、摘要、Linux 架构和 Go 入口。校验未通过会保留旧安装。升级数据库前仍须按企业流程备份。服务端、PostgreSQL、Rill 和浏览器由管理员单独更新。

## 运维约束

- 遵循 [XDG 用户目录](https://specifications.freedesktop.org/basedir/latest/)。程序、图标和安装记录位于 `$XDG_DATA_HOME/zhiheng-desktop`，菜单文件为 `$XDG_DATA_HOME/applications/com.zhiheng.Desktop.desktop`。未设置时用 `~/.local/share`。支持空格和中文路径，拒绝在桌面条目中有特殊含义的字符。
- 每个平台根地址单独使用 `$XDG_STATE_HOME/zhiheng-desktop` 下的浏览器[用户目录](https://chromium.googlesource.com/chromium/src/+/main/docs/user_data_dir.md)，默认根为 `~/.local/state`。独立窗口不会复用日常浏览器个人资料。只指定入口，不拼接命令字符串，也不关闭证书检查或浏览器沙箱。
- 通过已有的桌面防火墙和浏览器管理策略仅放行可信平台和企业身份服务，统一更新浏览器。启动前会检查目标解析结果。终端全局网络限制仍由组织网络策略执行。
- 升级时运行新程序的 `--install`，保留配置。如用户更改了菜单文件、程序或图标，安装器会停止并提示。`--uninstall` 只移除受管文件。卸载前请主动退出登录，管理员也可从「在线会话」撤销。配置目录、下载文件和集中数据库都会保留。

## 验收

`make desktop-test` 使用本地已有的 Linux amd64 镜像和禁网临时文件系统，非 root 运行实际安装器。验证首次安装、变更保护、更新、回环健康检查、三个入口的程序参数、用户目录隔离和卸载。还会启动真实本机 Go 后端和临时 PostgreSQL，核对本地与远程切换、端口释放、签名验收及损坏更新拒绝。容器中的 Rill 健康检查和浏览器使用测试替身，真实引擎另由 Compose 回归覆盖。`make browser` 另在构建机的真实 Chromium 测试应用窗口打开和登录后的页面路由。企业终端验收仍应核对目标发行版菜单、字体、证书、浏览器策略和单点登录。
