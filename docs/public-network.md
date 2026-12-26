# 公网部署与切换

服务器运行 Linux amd64、Docker Compose v2 和同机 Nginx。浏览器和 [1.4.1 及以上桌面客户端](desktop.md)共用一个 HTTPS 地址，可使用完整域名或公网 IP。每个安装的网络模式由运维在 `.env` 中设置，切换后重新运行启动脚本。网页显示当前状态，不能修改开关。

| 配置 | 浏览器及桌面入口 | 平台主动连接 |
| --- | --- | --- |
| `ZH_NETWORK_MODE=intranet` 或未设置 | 本机或内网，拒绝代理标记的外部来源 | 仅私网或回环 |
| `ZH_NETWORK_MODE=public` | 生产模式下经同机 HTTPS 代理访问 | 保留内网连接，已登记的服务还可通过 HTTPS、WSS 或校验证书的数据库 TLS 连接公网 |

公网模式对整个安装生效。启用前请核对 `secrets/services.json` 中各个模型、身份源、知识库、工具、消息渠道、业务数据库和遥测服务的实际目的地、凭据和授权范围。已配置的域名可能开始接受业务数据。需要限定具体出口时，在服务器或云网络侧按目标限制。网络开关不替代防火墙，不控制浏览器、独立执行器或第三方服务自己的网络。

## 1. 准备生产实例

- 从源码部署时，使用本版本的 [构建步骤](../README.md#从源码启动) 生成三个镜像。生产安装目录需包含当前版本的 `compose.yaml`、`scripts/` 和 `deploy/`。如使用相应的离线包，先按[安装手册](operations.md#2-首次安装)校验并载入镜像。
- 只在新目录运行一次 `sh scripts/init.sh production`。已有生产实例先备份，保留项目名、数据卷、密钥和服务配置，更新应用镜像、Compose 模板与启动脚本。不要把演示数据库改成生产库。已有模板中必须包含 `ZH_NETWORK_MODE` 对应用容器的传递。
- 每个独立客户使用不同的安装目录、Compose 项目名、域名、密钥和卷。同机部署还要分开 `ZH_PORT`、`ZH_BACK_PREFIX` 和 Nginx 日志格式、限流区名称。工作空间仍共用账号体系和数据库，具体见[工作空间边界](workspaces.md#部署)。

只编辑以下几项，示例中的域名替换为实际小写域名或公网 IP。其余由初始化脚本生成的值保持不变。

```dotenv
ZH_MODE=production
ZH_NETWORK_MODE=public
ZH_BIND=127.0.0.1
ZH_PORT=8710
ZH_PUBLIC_URL=https://bi.example.com
```

## 2. 配置入口

1. 使用域名时，将域名解析到服务器并准备匹配的证书。直接使用公网 IP 时，证书的主题备用名称（SAN）中需包含对应的 IP 地址。自签名证书需核对指纹、在客户端建立信任并在到期前手动更换。只对外开放业务 HTTPS 端口。应用的 8710 端口留在回环地址，数据库、Rill 和平台私有接口不对外映射。不要转发本机演示端口。
2. 将 [Nginx 模板](../deploy/nginx.conf.example) 放入主机 Nginx 的 `http` 配置下。替换模板内所有 `bi.corp.example`、证书路径和上游端口。使用非默认 HTTPS 端口时，修改 `listen` 和 `ZH_PUBLIC_URL`，并把 `proxy_set_header Host` 的值设为含端口的固定主机名，如 `bi.example.com:8443`。
3. 保留 [proxy_set_header](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header) 设置。代理应覆盖 `X-Forwarded-Proto` 为 `https`，覆盖 `X-Forwarded-For` 和 `X-Real-IP` 为单个真实客户端地址。应用以此执行入口检查及每客户端限流。不要直接透传客户端提交的转发头。多层代理需先在入口按受信代理列表还原真实来源，否则内网模式可能只看见前置代理的私网地址。
4. 在安装目录运行 `sh scripts/start.sh`。确认同机 Nginx 配置检查通过后重载。首次上线可先在防火墙限制来源，完成初始化再开放。

```sh
nginx -t && nginx -s reload
curl -fsS https://bi.example.com/readyz
curl -fsS https://bi.example.com/api/info
```

就绪接口应返回 `status=ready`，信息接口应包含 `publicNetwork=true` 和 `demo=false`。首次用 `admin` 和受控读取的 `ZH_ADMIN_PASSWORD` 初始化并更换密码。用未登录会话请求 `/api/me` 应返回 401。通过反向代理以外的方式直接访问应用端口会被拒绝。

桌面端需要用当前源码重新构建，选择「已有服务」并填写同一 HTTPS 地址。公网连接要求证书受客户端信任，且服务端已开启公网模式。客户端签名更新源和桌面本机模式仍使用原有内网策略。

## 3. 关闭公网访问

先关闭云安全组或入口的公网访问，保留内网管理通道。将 `ZH_NETWORK_MODE` 改回 `intranet`，核对内网 DNS、证书、`ZH_PUBLIC_URL` 和身份回调地址，再运行 `sh scripts/start.sh`。请勿只执行 `docker compose restart`，它不会重新读取容器环境。切换不会清空数据。公网服务将不可达，已送出的请求无法撤回。

在开发机可用 `python3 scripts/qa_network.py` 分别用域名和 IP 证书复测两个模式。需要三个已构建的项目镜像、`nginx:stable-alpine`、OpenSSL 和可用的 `172.16.219.0/24` 子网。脚本只在回环端口上启动临时实例，使用测试证书和模拟外部来源，结束后清理本次创建的容器和卷。
