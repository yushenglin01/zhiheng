# 知衡桌面客户端

在已有知衡平台的环境，使用「已有服务」即可直接进入团队协作。仅在需要独立数据时启用「本机服务」。桌面端不安装模型，也不读取 ChatGPT 登录信息。已接入的模型和授权范围由所连接的服务决定。

| 系统 | 构建目标 | 使用方式 |
| --- | --- | --- |
| Windows x64 | `windows-amd64` | 运行 EXE 安装到个人目录，或完整解压 ZIP，启动「知衡.exe」 |
| macOS Apple 芯片 | `darwin-arm64` | 打开 arm64 DMG，把「知衡」拖到「应用程序」，也可解压 ZIP |
| macOS Intel | `darwin-amd64` | 打开 x64 DMG 或解压 x64 ZIP |
| Linux amd64 | `make desktop` | 通过当前用户的应用菜单打开，详见下文 |

## Windows 与 macOS

桌面端从 **1.4.1** 起支持已开启公网访问的 HTTPS 域名和 IP。客户端和平台独立编号，连接平台 1.4.0 时，客户端仍显示 1.4.1。首次使用公网入口前请确认服务端也已部署支持公网模式的构建。更换客户端时保留原用户目录，即可继续使用最近连接和上次选择的页面。

在「关于知衡」或连接页版本号的悬停提示中查看客户端构建提交。管理员可在平台「运行状态」核对服务端构建提交。`+dirty` 表示构建时工作区还有未提交的更改。无 Git 记录的源码构建会省略提交号。

1. 首次打开选择「已有服务」。输入组织提供的 HTTPS 根地址。公网连接请使用已开启[公网模式](public-network.md)的完整域名或公网 IP，证书必须受客户端信任。仅回环地址允许 HTTP，不接受路径、用户名、密码、查询串和片段。预填的 `http://localhost:8722` 只在运行[合成 GPT 预览](codex-demo.md)的同一台主机有效。
2. 选择首页、团队协作、数字员工或智能问数。连接前检测 DNS、`/readyz` 和 `/api/info`，拒绝重定向、混合公网和私网的 DNS 结果及不符合知衡格式的响应。公网服务必须返回 `publicNetwork=true` 且 `demo=false`。页面只加载当前服务的资源，外站登录跳转和外部弹窗会被拦截。需要跨站身份认证时请使用组织维护的浏览器。
3. 选择自动连接可在下次启动时直接打开上次页面。从应用菜单或托盘选择「切换连接」，也可按 `Cmd/Ctrl+Shift+K`。以 `--choose` 启动可跳过自动连接。最近记录保留八个服务，在列表中移除连接会清除该服务本机的登录状态及缓存。登录过的设备还可在服务端撤销会话。
4. 业务窗口与连接页分离，各服务的站点存储和 Cookie 按地址隔离。Windows 使用独立的加密 Cookie 存储。macOS 开发包使用内存会话，退出后重新登录，服务和入口选择仍会保留。关闭窗口会收起到托盘或菜单栏，选择「退出知衡」才停止由桌面端启动的本机后端。
5. 按 `Cmd/Ctrl+1` 至 `Cmd/Ctrl+4` 切换工作入口，按 `Cmd/Ctrl+R` 可重新加载当前服务的前端。团队简报的 Word、PowerPoint、PDF 和 Markdown 导出沿用平台的权限和下载流程。

### 本机配置

在「本机服务」中打开配置目录，按下文[本机模式](#本机模式)准备 PostgreSQL、Rill 和 `local.json`。桌面程序包含知衡 Go 后端及当前前端。数据、账号和服务配置独立于其他实例。默认配置目录为 macOS 的 `~/Library/Application Support/知衡/connection` 或 Windows 的 `%APPDATA%\知衡\connection`。以客户端实际打开的位置为准。

- macOS 目录权限使用 0700，配置文件使用 0600。Windows 使用个人 NTFS 目录，配置及目录只能授权当前账号、SYSTEM 和本机管理员。拒绝符号链接和共享可读的配置。
- 在 Windows 和 macOS 上可以设 `publicPort` 为 0，系统分配空闲的回环端口。私有服务、Rill 与数据库端口仍须固定且互不冲突。程序实际绑定并启动后才通知窗口加载。退出时关闭控制管道，父进程意外退出也会触发停止。
- 本机模式不会沿用中心平台的模型、历史数据、任务或当前预览中的 Codex 配对。若要继续查看同一任务，连接原服务并使用原发起人账号登录。

### 构建与验收

需要 Go、Node.js、npm 和项目的前端依赖。使用当前受支持的 Node 版本，建议 24 或更高。macOS 构建需要命令行开发工具。构建机首次需要取得 npm 依赖、Electron 及打包工具，终端不需要另装浏览器或 Go。

```sh
make deps
make desktop-deps
make desktop-all
make desktop-smoke
```

`make desktop-all` 在 Mac 上构建三个目标。单独构建可运行 `make desktop-app DESKTOP_TARGET=windows-amd64` 或替换为表中相应目标。Windows 上可直接运行 `npm --prefix web ci`、`npm --prefix web run build`、`npm --prefix desktop ci --ignore-scripts`、`node desktop/scripts/build.cjs windows-amd64` 和 `node desktop/tests/smoke.cjs`。

安装包、ZIP 和 SHA-256 文件位于 `artifacts/desktop`。可通过 `ZH_ELECTRON_CACHE` 指定已预置官方 ZIP 的绝对目录，文件名与 Electron 官方分发一致，脚本会按锁定版本的摘要复核。打包只收录客户端程序、图标、依赖许可和当前目标架构的后端。默认使用 macOS 本机临时签名，未做 Apple 分发签名或公证，Windows 未使用发行方签名。组织分发前请使用自己的签名和公证流程，并对最终文件重新生成摘要和更新签名。请保留系统安全设置。

- `node desktop/tests/smoke.cjs` 运行当前平台的成品，也可在后面传入可执行文件路径。临时回环服务验证连接、非法输入、跨站阻断、重启恢复、切换、登录隔离和记录清除。测试程序仅为此次运行传入临时调试端口和独立用户目录。
- 验证升级时，将 `ZH_DESKTOP_PREVIOUS_EXE` 设为旧版的可执行文件绝对路径，再运行上述命令。测试先用旧版保存服务地址和「数字员工」页，再用当前版本打开同一临时目录，核对自动恢复结果。
- `node desktop/tests/local.cjs` 需要 Docker 和项目 PostgreSQL 镜像。它启动真实的后端、临时 PostgreSQL 和模拟 Rill 健康接口，检查登录页和关闭后的端口。
- [GPT 预览说明](codex-demo.md)包含从桌面端发起真实云端任务的可选步骤。常规测试不调用云端模型。

### Windows 与 macOS 更新

发布新版时同步修改 `internal/desktoprelease/package.go` 的 `Version`、`desktop/package.json` 和锁文件根包的版本。构建脚本核对三处，启动时再比对桌面程序和更新组件。签发程序会拒绝原始构建文件名中与目标架构或当前桌面版本不符的安装包。请保留上一版安装包和摘要，使用新版本号发布变更。同版本或更低版本的清单不会触发下载。

管理员在个人配置目录按下文[内网签名更新](#内网签名更新)格式放置 `updates.json`。默认不开启自动检查。`automatic` 为真时启动检查。也可以从托盘选择「检查更新」。以安装包完成组织签名后的最终文件为准，在受保护的签发机运行以下示例，第三个参数可换为 `darwin/amd64` 或 `windows/amd64`。

```sh
go run ./cmd/desktopfeed /secure/signing-key.pem artifacts/desktop/Zhiheng-1.4.1-macOS-arm64.dmg darwin/arm64 > release.json
```

按构建目标在内网 HTTPS 服务器发布 `/desktop/<目标>/release.json` 和 `/desktop/<目标>/<版本>/Zhiheng.dmg`。Windows 使用 `Zhiheng-Setup.exe`。签名前由发布员确认包内应用、平台架构和版本。客户端按目标、版本、长度和 SHA-256 验证签名，下载到专用目录，二次核对版本与文件后提示打开安装包。安装由用户在系统中确认。更新失败会保留当前程序。远程业务页面随服务端发布，客户端本身的升级需重新打包。

## Linux amd64 桌面端

适合使用统一内网平台的 Linux 图形终端。知衡桌面程序是 Go 编写的当前用户安装器和启动器，调用组织维护的 Chromium、Chrome 或 Edge 以应用窗口运行。菜单中有知衡首页、智能问数和数字员工三个入口。默认连接统一内网服务器，也可按需启用内置的 Go 后端。两个模式独立保存登录会话。本地后端依赖终端上单独部署的 PostgreSQL 和 Rill，不复制中心平台的数据。

### 安装

在源码根目录运行 `make desktop`，只编译 `bin/linux_amd64/zhiheng-desktop`。可在构建机完成并按企业流程校验后分发这一个文件，终端无需 Go。生产平台需有受信任的 HTTPS 证书。公网域名或公网 IP 必须对应开启公网模式的生产平台。只允许本机回环地址使用 HTTP。不要把密码、令牌、路径或查询参数放入地址。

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

## Linux 运维约束

- 遵循 [XDG 用户目录](https://specifications.freedesktop.org/basedir/latest/)。程序、图标和安装记录位于 `$XDG_DATA_HOME/zhiheng-desktop`，菜单文件为 `$XDG_DATA_HOME/applications/com.zhiheng.Desktop.desktop`。未设置时用 `~/.local/share`。支持空格和中文路径，拒绝在桌面条目中有特殊含义的字符。
- 每个平台根地址单独使用 `$XDG_STATE_HOME/zhiheng-desktop` 下的浏览器[用户目录](https://chromium.googlesource.com/chromium/src/+/main/docs/user_data_dir.md)，默认根为 `~/.local/state`。独立窗口不会复用日常浏览器个人资料。只指定入口，不拼接命令字符串，也不关闭证书检查或浏览器沙箱。
- 通过已有的桌面防火墙和浏览器管理策略仅放行可信平台和企业身份服务，统一更新浏览器。启动前会检查目标解析结果。终端全局网络限制仍由组织网络策略执行。
- 升级时运行新程序的 `--install`，保留配置。如用户更改了菜单文件、程序或图标，安装器会停止并提示。`--uninstall` 只移除受管文件。卸载前请主动退出登录，管理员也可从「在线会话」撤销。配置目录、下载文件和集中数据库都会保留。

## Linux 验收

`make desktop-test` 使用本地已有的 Linux amd64 镜像和禁网临时文件系统，非 root 运行实际安装器。验证首次安装、变更保护、更新、回环健康检查、三个入口的程序参数、用户目录隔离和卸载。还会启动真实本机 Go 后端和临时 PostgreSQL，核对本地与远程切换、端口释放、签名验收及损坏更新拒绝。容器中的 Rill 健康检查和浏览器使用测试替身，真实引擎另由 Compose 回归覆盖。`make browser` 另在构建机的真实 Chromium 测试应用窗口打开和登录后的页面路由。企业终端验收仍应核对目标发行版菜单、字体、证书、浏览器策略和单点登录。
