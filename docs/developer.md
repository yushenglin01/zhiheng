# 开发者中心

入口在「智能中心 → 开发者中心」。每个集成使用独立的个人令牌与必要的资源范围。接口绑定签发时的账号版本和工作空间。

## 接口文档与调试

按需在 `secrets/services.json` 顶层配置 `"openapi": {"enabled": true, "interactive": false}`，默认关闭。授予 `ai:developer:docs` 后可在「开发者中心 → 接口文档」查看和下载当前空间的 [OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0.html) JSON。登录后可通过 `/swagger-ui.html` 进入平台内置浏览器或读取 `/api/openapi.json`，独立空间使用 `/api/w/{编号}/openapi.json`。规范由服务端根据个人令牌接口清单和已启用的协议生成，涵盖业务接入面。系统管理、会话和内部维护接口不对接入方开放。

联调时将 `interactive` 设为 `true`，单独授予 `ai:developer:try` 和签发令牌权限。页面支持筛选操作、查看字段和响应结构、修改示例并发送真实请求。使用短期、限定用途的个人令牌。浏览器只向当前空间同源接口发送，不携带会话 Cookie，不跟随跳转，不保存到本地存储。每次发送清空输入的令牌。调试器限制显示 1 MiB，离开页面停止等待。调试可能发起实际任务和生成业务事件，优先使用独立测试空间。关闭调试不会撤销已签发令牌。

## 令牌与接入

角色授予 `ai:developer:view` 后可查看并撤销本人的令牌或订阅。签发需 `ai:developer:issue`，在同一角色下授予所需业务动作。可选用途只显示当前角色的交集。管理通知另需 `ai:developer:hook`。

- 在「个人令牌」中选择用途、有效期 1 至 90 天、数据源或员工，签发后立即转存密钥管理系统。每人每空间最多同时持有 20 枚有效令牌。数据库仅持有摘要和显示前缀。
- 从页面复制当前空间接口前缀。正式环境使用内网 HTTPS，在请求头传递 `Authorization: Bearer <令牌>` 和 `Content-Type: application/json`。避免携带 Cookie，禁止在 URL、日志、公开网页中写入令牌。调用上限每枚每分钟 120 次，仍受具体业务的个人限额约束。
- 只允许下表列出的路径，禁止访问会话、系统管理、开发者中心和数据导出。每次重新核对角色、资源、行列授权与账户状态。未经授权返回 403，无效凭据返回 401。收到 429 时退避。审核要求对令牌调用仍然有效。

| 用途 | 路径（相对当前空间） | 输入或限制 |
|---|---|---|
| query | POST /query | sourceId、metrics、from、to 等语义计划，需要可见数据源，不开放 export |
| ask | POST /ask | sourceId、question，仅新建对话 |
| search | POST /search | query、answer，遵守本人的文档权限 |
| agent | POST /ai/agents/{id}/run | key 为 16 至 64 位业务请求标识，question 为单次输入。可传 skillId。数据技能另需 ask 和 sourceId，知识技能另需 search |
| agent | GET /ai/runs/{id} | 只可读取同一令牌创建的请求，遇到 pending 等待复核 |
| agent | GET /a2a/card、POST /a2a | 启用内网 A2A 后提供。只列出本令牌已授权的可用员工，任务归属于单枚令牌 |
| event | POST /ai/events | eventId、topic、content，按本人已启用的[触发器](triggers.md)派发，可能启动后续任务 |

员工调用不能传入历史消息、文件、个人记忆、模型覆盖或工具参数，禁止工具技能。相同 key 仅在同一令牌和相同请求下重用。撤销会取消尚未完成的直接员工请求。已执行的业务事件及已被其他系统接收的工作不能回滚。

## 内网 A2A

在 `secrets/services.json` 顶层设置 `"a2a": true` 开放入站，默认关闭。当前实现 [A2A v0.3.0 JSON-RPC](https://a2a-protocol.org/v0.3.0/specification/) 的纯文本任务子集，可对照[协议数据结构](https://github.com/a2aproject/A2A/blob/v0.3.0/specification/json/a2a.json)。客户端应使用相同版本。匿名 GET `/.well-known/agent-card.json` 或 `/api/a2a/card` 只返回最小名片。用个人令牌读取当前空间的 `/a2a/card` 获得可调员工，以 `message.metadata.skillId` 选择名片中的员工编号。可选 `agentSkillId`、`sourceId` 指定获准的员工技能与数据源。

```json
{
  "jsonrpc": "2.0",
  "id": "example-1",
  "method": "message/send",
  "params": {
    "message": {
      "kind": "message",
      "role": "user",
      "messageId": "new-message-001",
      "metadata": {"skillId": "1"},
      "parts": [{"kind":"text", "text":"请列出本周工作计划。"}]
    },
    "configuration": {"blocking": false, "acceptedOutputModes":["text/plain"]}
  }
}
```

将示例中的编号替换为授权名片的 `id`。同一令牌下重复提交相同 `messageId` 和输入，返回原任务。`tasks/get`、`tasks/cancel`、`tasks/resubscribe` 的参数为 `{"id":"返回的任务编号"}`。`message/stream` 返回 SSE 状态和通过权限复核的文本制品。需要审批时等待平台审批，使用查询或重新订阅继续。单次阻塞或流等待最多 50 秒。`contextId` 仅用于关联，不引入历史，暂不接收文件、通知 URL、向原任务追加内容或调用工具型员工。

出站复用内网工具目录、逐次审批和角色授权。配置示例合并到 `mcp` 清单，使用独立的最小权限对端令牌，禁止真实凭据入库。空间需额外获准使用此工具服务。平台只向登记的 HTTPS 地址提交审核过的问题和对端技能标识，不转发用户身份或模型自选请求头。请在网络出口只放行获批对端。

```json
{
  "mcp": {
    "planning_peer": {
      "transport": "a2a",
      "endpoint": "https://planning.corp.example/api/a2a",
      "key": "<由运维替换为对端专用只读令牌>",
      "timeout": 35,
      "tools": {
        "plan_summary": {"readOnly": true, "peerSkill": "1", "peerStream": true}
      }
    }
  }
}
```

在工具管理登记 `planning_peer / plan_summary`，执行连通性校验。对端需提供 `{endpoint}/card`。设置 `peerStream` 为 `false` 使用同步发送加任务查询，设为 `true` 接收 SSE。回复正文最多 16000 字，单次响应限 1 MiB。不得配置写操作或可绕过对端行列权限的共享账号。

## 出站通知

运维首先在 `secrets/services.json` 配置接收端。每个接收端用独立随机 32 字节密钥，按标准 Base64 编码加上 `whsec_` 前缀。示例中的占位符需替换。证书必须由应用信任，禁用公网出口。程序禁止代理、跳转和连接公网 IP。普通用户只能选择清单别名，不能自行填写 URL 或读取密钥。

```json
{
  "webhooks": {
    "sales_ops": {
      "name": "运营事件中心",
      "endpoint": "https://notify.intra.example/zhiheng",
      "key": "whsec_<替换为专用密钥>",
      "minRole": "manager",
      "departments": ["华东运营"]
    }
  }
}
```

在「出站通知」选中本人事件并测试。只发送状态。主题分别为 `agent.finished`（独立员工执行结束）、`workflow.finished`（发起人的流程结束）、`board.finished`（任务板完成）、`media.finished`（媒体任务处理结束）、`business.event`（本人提交业务事件）及 `control.test`。正文是 UTF-8 JSON，以下为示例。

```json
{"type":"agent.finished","timestamp":"2026-12-01T03:12:58Z","data":{"workspaceId":1,"id":25,"phase":"succeeded"}}
```

`data.id` 对应运行编号，测试及业务入口的编号为 0。正文不携带原业务事件、源用户、问题或取数结果。发生时间在重投时不变。

按 [Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md) 验签。先校验 `webhook-timestamp` 为秒级 Unix 时间且与服务器相差不超过 5 分钟。使用去前缀、Base64 解码后的密钥，以 HMAC-SHA256 对 `webhook-id + "." + webhook-timestamp + "." + 原始正文` 计算签名。将 `v1,` 加上标准 Base64 签名后与 `webhook-signature` 作恒定时间比较。验签成功后以消息编号持久化去重，再处理或入队，应在 8 秒内返回 2xx。

原业务事务持久化投递记录，后台重新确认授权及目标配置后发送。网络错误、408、429 和 5xx 自动重试 4 次，间隔为 3 秒、30 秒、2 分钟和 10 分钟。进程中断可在租约过期后恢复，接收方可能收到重复消息。其他故障人工核查后在「投递记录」重试。更改密钥、地址、账号版本后取消旧订阅并重新订阅。恢复到空库时个人令牌统一撤销，订阅停用，待投递通知取消，原库不变。需要复核并重新签发。旧工作流和触发器的单独入口凭证需按原有业务流程核查及轮换。

隔离验收用 `make developer-test`、`make contracts`、`make browser` 和 `make restore-test`。
