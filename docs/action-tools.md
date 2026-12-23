# 联网工具、脚本沙箱与公共技能市场

这些能力默认关闭，限默认工作空间。应用沿用内网连接策略。配对的 Node.js 执行器从本机回环端口领取请求，执行器可以访问外部服务和本机 Docker。应用容器无需挂载 Docker 套接字。请将执行器放在受控机器上，限制服务的访问范围。演示环境应仅绑定 127.0.0.1。

## 操作路径

1. 在「工具管理」选择「创建扩展员工」。每个服务分别创建一项工具、一个技能和一名需审批的员工。若已创建，可直接在「数字员工」选择。
2. 给操作员分配所需员工，在同一角色中授予 `ai:agent:view`、`ai:agent:run`、`ai:tool:execute` 和下表中的专用权限。按需提供 `ai:run:view`、`ai:run:cancel`。审批人需要 `ai:review:view`、`ai:review:decide` 及对应员工范围。不能审批本人申请，管理员发起的任务还需要另一位管理员审批。
3. 填写参数，可以先点「填入示例」。补充审批说明后点「提交审批」。参数及说明会留在知衡的任务与审核记录中。不要填入凭据、个人资料和内部机密。
4. 另一名审批人在「审批中心」核对实际参数后批准或驳回。执行前重新验证用户、角色、服务版本、参数和工具策略。每次只执行本次批准的任务。申请人可在员工对话、任务板和运行记录查看输出。

| 员工与服务别名 | 额外权限 | 输入与边界 |
| --- | --- | --- |
| 联网搜索员 `public_search` | `ai:tool:web` | 单行搜索词最多 300 字，1 至 6 条结果，默认 4 条。只向 [Exa MCP](https://exa.ai/mcp) 传搜索词和条数。 |
| 网页操作员 `public_browser` | `ai:tool:web` | 使用全新 Chromium 会话，读取获准主机的 HTTPS 页面。最多 8 步，支持点击、填写、按键、等待可见和读取文字。 |
| 脚本执行员 `script_lab` | `ai:tool:sandbox` | 选择 Shell（/bin/sh）或 Python 3.13，输入正文和可选标准输入。每个字段最多 2000 字，参数 JSON 最多 16 KiB。 |
| 项目执行员 `project_lab` | `ai:tool:sandbox`，项目与依赖需 `ai:tool:project`，技能脚本需 `ai:tool:package` | 可读写本人的项目，使用固定依赖，或执行已启用技能中的脚本。 |
| 跨站网页操作员 `session_browser` | `ai:tool:web`，会话需 `ai:tool:session`，上传需 `ai:tool:upload` 和 `ai:tool:project` | 在独立浏览上下文间切换，按需复用本人的登录状态，向指定端点提交一份文件。 |

基础网页操作员按 CSS 选择器匹配首个元素，省略操作时读取页面正文。页面只能从同一来源发出 GET 请求，禁止外站跳转、WebSocket、文件上传和登录凭据，遇到重定向请填最终网址。请求按已核验的 IPv4 地址建立 TLS 连接，最多 50 个请求、6 MiB 响应。站点脚本、表单和页面内容都不可信。即使只允许 GET，仍需确认点击或按键不会触发写操作。搜索结果的来源链接会在使用者自己的浏览器中打开。

脚本在无网络、无主机挂载的临时 Linux 容器执行。使用非 root 用户、只读根目录、16 MiB 临时目录、128 MiB 内存、0.5 CPU 和最多 32 个进程。执行限时 10 秒，标准输出和标准错误合计上限 16000 字节。超时、非零退出和输出超限都会报错。基础脚本执行员只使用镜像内置命令和标准库，运行结束后丢弃临时文件。不要把容器隔离当成允许执行来历不明代码的理由。

## 跨任务使用项目和会话

1. 通过「数字员工 → 我的项目」新建项目，可导入文件或文件夹。每人最多 25 个项目。项目只对本人开放，最多 32 个文件，单件 192 KiB、合计 256 KiB。只允许普通相对路径。项目不映射宿主目录。
2. 选择「项目执行员」和项目版本。用 Python 或 Shell 操作当前目录，或选择已启用的技能脚本。脚本参数以 JSON 字符串数组传入，例如 `["--file","report.txt"]`。程序可访问整个项目，审批前核对代码、参数和依赖。运行成功、权限和项目版本仍有效时才保存新快照。每次写入替换当前快照，版本号用于并发校验，不保留所有历史文件。删除后的项目编码不能再使用。
3. 在「安装离线依赖」选择已登记的版本，最多 6 个。每次执行重新校验文件摘要，容器内通过 pip 离线安装，不下载其他依赖。项目会保留锁定版本，可在「我的项目」选择清除。临时任务的依赖仅本次有效。
4. 选择「跨站网页操作员」。留空会话名时全新打开。填写 2 至 32 位会话名后，必须从启用会话的站点开始。登录后仅保存该站点的安全 Cookie 和本地存储，按账号、会话和站点分离加密，最长 12 小时，站点自身可能更早过期。输入对应名称可清除本人会话。禁止把登录凭据写入网页步骤或模型任务。
5. 需要跨站时添加「跨站打开」并填写下一站的完整 HTTPS 地址。跨站后使用独立页面，站点间不传递登录状态。每个请求限 8 步。上传需选择项目、相对路径、文件输入框的 CSS 选择器及已登记的完整提交地址。仅支持同一来源的 multipart POST 表单和单一非空文件。执行器核对表单和文件摘要后直接发送这一份文件，忽略隐藏字段。需要动态令牌、依赖多域跳转或专有上传流程的网站需专门适配。

审批人能看到项目版本、文件数、依赖、参数、脚本或上传文件摘要。具有技能查看或对应脚本权限时可核对技能源码。上传前应复核接收地址及文件内容。已提交的外部操作无法靠取消任务撤销。项目或脚本版本改变后，旧申请不能批准，可由审批人驳回后重新发起。

## 四人协作示例

在「协作团队」添加以上三名工具员工，另选一名绑定文本模型的员工担任主编。每名员工只能归属一个团队。操作者需要对所有成员拥有 `ai:team:view` 和 `ai:team:run`，需要共享摘要时另授 `ai:team:discuss`。

打开「与团队对话」，输入下面的目标，允许成员模型阅读前置摘要并选择 1 轮讨论。确认所选模型的接收范围后生成分工草案。

> @联网搜索员 查找 Playwright 官方入门文档；@网页操作员 打开官网并读取安装页标题；@脚本执行员 统计五条合成用例的通过率

- 搜索词填 `Playwright installation site:playwright.dev`。
- 网页填 `https://playwright.dev/`。先点击 `a[href="/docs/intro"]`，再读取 `h1`。
- Python 脚本使用下方内容，标准输入填 `ok ok fail ok ok`。

```python
import sys
cases = sys.stdin.read().split()
passed = cases.count("ok")
print(f"合成用例共 {len(cases)} 条，通过 {passed} 条，通过率 {passed / len(cases):.0%}")
```

确认并派发后，工具员工先等待逐项审批。主编在前置任务完成后根据摘要汇总。示例可核对页面标题、实际来源网址和合成结果 4/5（80%）。网页与搜索结果只作为参考材料。模型不会自动执行其返回的脚本。

## 公共技能市场

进入「技能管理 → 公共技能市场」。只有点击搜索或浏览热门才向 [ClawHub](https://docs.openclaw.ai/clawhub/http-api) 查询，目录短时缓存 90 秒。需要 `ai:skill:public`，安装另需 `ai:skill:create`。组织市场仍可离线使用。

- 选择发布者与技能，预览原始文档、许可、扫描提示、文件名与 SHA-256。仅接受指定版本扫描状态为 clean 的条目，扫描有提示仍需人工审查。文件内容按原始字节数和 SHA-256 校验。摘要用于核对内容一致性，不能证明作者身份或指令可信。
- 读取 UTF-8 的 SKILL.md 正文，最多读取 64 KiB。超过 3000 字须在预览区选择完整段落。可额外勾选 references 和 templates 下的 .md 或 .txt 文本，最多预览 3 份小文件，每份不超过 12000 字节，选中内容和文件名合计最多 4000 字。
- 可预览 scripts 目录下最多 4 份符合条件的 UTF-8 Python 或 Shell 脚本，每份上限 16 KiB。默认不选。展开源码，逐一核对用途、路径和参数再勾选。其余文件跳过。
- 安装时重新读取相同发布者和版本，校验文件清单及所选内容。副本默认停用，README 记录来源。安装不会执行包内代码、注册工具、安装依赖或导入第三方环境配置。启用后经项目执行员选定单一入口脚本，版本和摘要在运行前重新校验。脚本所需的其他文件须在项目中提供。
- 在技能列表复核后手动启用。需要更新时先以新编码导入，对比后再切换绑定。

## 运维配对

从当前源码构建应用。在运行执行器的主机准备 Node.js 22 或更高版本、Python 3.11 或更高版本、Docker 和项目 web 目录的 npm 依赖。macOS 使用系统安装的 Google Chrome，Linux 使用 Playwright 安装的 Chromium。请在同一台机器上运行执行器和知衡的回环端口，使用单个应用实例。

以下命令从源码根目录运行。使用已部署当前应用镜像的独立 Compose 项目，按实际配置调整路径和端口。请保留 `make preview` 的原始预览目录，该命令会检查服务清单是否为空。服务清单与配对文件所在目录只允许本人访问，配对文件权限为 0600。服务清单需允许容器中的应用用户读取。

```sh
instance=/srv/zhiheng
docker pull python@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e
python3 scripts/tool-worker/setup.py \
  --services "$instance/secrets/services.json" \
  --worker-file "$instance/secrets/actions.json" \
  --port 8710 --hosts playwright.dev docs.python.org
docker compose --project-directory "$instance" -f "$instance/compose.yaml" up -d --no-deps --force-recreate app
python3 scripts/tool-worker/start.py "$instance/secrets/actions.json"
```

确认 Compose 中已将上述 services.json 挂载为应用的 `ZH_SERVICES_FILE`。安装脚本合并原服务清单，保留其他服务，改写前生成私有备份。使用精确主机名，不接受通配符或 IP 地址。可用 `--no-market` 关闭公共目录。仅当机器使用受控代理将这些已批准域名映射至 198.18.0.0/15 时才使用 `--synthetic-dns`，其余私有和保留地址仍然拒绝。

启动脚本用文件锁阻止重复启动，PID 与日志位于配对文件旁边。配置变化后需重建应用容器，核对 PID 对应的进程后停止旧执行器并重新启动。也可以前台运行 `node scripts/tool-worker/worker.mjs "$instance/secrets/actions.json"`。所有请求和响应使用时效性随机值与 HMAC 配对，任务不自动重发。停止执行器后已配置的调用会报不可用。需要正式停用时，在服务管理中停用相应扩展，并关闭公共目录。保留备份用于恢复。

### 配置项目与跨站服务

运维先将核准的纯 Python `*-py3-none-any.whl` 放入配对文件同级的 `wheels/`，从可信清单另行核对摘要。安装包总量每次不超过 2 MiB。下面的环境变量应由运维按实际批准范围填写。

```sh
python3 scripts/tool-worker/setup.py \
  --services "$instance/secrets/services.json" \
  --worker-file "$instance/secrets/actions.json" \
  --port 8710 --hosts playwright.dev docs.python.org \
  --workspace --site "$portal" --site "$receiver" \
  --session-host "$portal" --upload-target "https://$receiver/submit" \
  --wheel "$wheel_file=$wheel_sha256"
```

重新配对时提供完整的站点、接收地址和依赖列表，按上节重载。新的扩展分别创建员工，旧版网页和脚本员工继续使用原范围。网站需使用符合策略的 HTTPS 域名和可核验的证书。若站点需要手动登录，可在有界面的执行器终端运行以下命令，核实本人账号编号和会话名，在新窗口中完成登录后再确认保存。窗口仅允许同源访问，不读取已有浏览器用户目录。

```sh
node scripts/tool-worker/login.mjs "$instance/secrets/actions.json" "$user_id" "$profile" "https://$portal/login"
```

`--demo-sites` 仅用于本机合成验收。它使用配对目录下的 `fixtures/cert.pem` 和 `fixtures/key.pem` 在回环地址提供两个固定的测试站点 `session.zhiheng.example` 与 `files.zhiheng.example`。不要为真实业务开启该选项。执行器集成测试会自行创建临时证书。

### 升级与恢复

升级前等待在途任务结束，备份数据库、应用二进制、服务配置和执行器配对目录。当前源码使用迁移 061 保存个人项目，062 保存自动调用设置、记忆和个人技能。旧库默认关闭学习与自动调用，基础服务仍用原有参数。回退到旧版本时同时恢复匹配的数据库和应用、执行器版本。恢复原有备份会丢失备份之后的写入，应先另存新增交付文件。

## 验证

`make test` 运行 Go、前端和执行器常规测试。额外运行 `ZH_SANDBOX_TEST=1 ZH_BROWSER_TEST=1 node --test scripts/tool-worker/worker.test.mjs`，验证 Docker 隔离、快照、退出码、限时、取消、输出上限及 Chrome 登录复用、跨站、文件回执和会话清除。需要本地 Chrome 或 Chromium、Docker、固定镜像以及支持 `-addext` 的 OpenSSL。工具管理中的「测试」只检查配对与运行条件。外站的访问能力、页面结构和限流情况需用实际的公开示例验证。
