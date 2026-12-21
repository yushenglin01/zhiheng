# 消息渠道与内网中继

「消息渠道」支持企业微信智能机器人、钉钉企业机器人、飞书应用机器人的成员私聊。通用输入为单行文本，最多 500 字。默认单次执行，配对时可选连续追问。成员须先在知衡登录，选择员工、技能和获准的数据源，再在同一机器人的私聊窗口完成配对。

## 网络边界

默认没有机器人。只有组织已部署能在内网收发的消息系统、专有化版本或合规内网中继时才能启用。知衡不会登录厂商公网，不自动申请应用凭据，不为厂商建立公网回调地址。普通 SaaS 租户若需要访问公网，就保持该项为空。网关也必须禁止出网。只将厂商已认证、解密的成员单聊事件和已批准的群消息交给下方接口，限制来源、应用、租户和员工。知衡签名不能代替原厂验证。

## 配置和授权

在部署目录 `secrets/services.json` 的顶层按需增加 `channels`。示例中的密钥必须替换，入站和出站各用独立的 32 字节随机值，使用标准 Base64，保留 `whsec_` 前缀。可以在受控环境用 `openssl rand -base64 32` 分别生成，勿将值放进工单或源码。

```json
{
  "channels": {
    "ops_bot": {
      "name": "运营助手",
      "network": "feishu",
      "appId": "cli_example",
      "tenant": "example",
      "spaceId": 0,
      "endpoint": "https://im.intra.example/receive/ops",
      "incomingKey": "whsec_替换入站值",
      "outgoingKey": "whsec_替换出站值",
      "allowAnswers": false,
      "departments": ["华东运营"],
      "minRole": "member"
    }
  }
}
```

`network` 可选 `wecom`、`dingtalk` 或 `feishu`。每个应用只能配置一个空间，默认 0。飞书和钉钉必须填租户，企微中继需按机器人验证企业。回传仅允许固定的内网 HTTPS 端点，检查证书，不跟随重定向。配置变更后按运维手册在维护时段更新应用。签名密钥、回传策略等发生更改后，旧连接失效，用户须解绑再配对。

1. 在「角色管理」中给同一角色授予「消息渠道」查看和绑定、员工查看和运行、对应数据或知识权限。仅允许问数、知识和对话技能。审批员工仍需在平台复核。
2. 由用户生成配对码，在明确的机器人私聊中发送。配对码只能使用一次，有效期 10 分钟，重新生成使未使用的旧码失效。不可转发，持码者可绑定自己的私聊身份。平台只保存摘要，不展示渠道账号标识。
3. 默认仅回传任务状态。允许回复答案需要运维启用 `allowAnswers`、角色授权 `ai:channel:reply`、配对人主动勾选。启用后会发送获准的答案摘要和引用，进行标记转义，过长时按 UTF-8 边界截断。完整内容请从平台查阅。
4. 可选 `ai:channel:signal` 和 `ai:trigger:emit`，勾选后另行派发本人 `channel_message` 规则。规则使用渠道代码、发送者和消息正文。解绑会停止直接请求和未派发事件，已经交给网关或已经派发的独立任务无法撤回。

## 中继端开发

[Go 接口](../sdk/relay/relay.go) 仅依赖标准库。入站调用 `relay.Headers(inKey, spaceID, alias, raw)`，其中密钥是解码后的字节，`raw` 是实际发送的 UTF-8 JSON。发送至 `POST /api/channels/incoming/ops_bot`，空间 2 则为 `/api/w/2/channels/incoming/ops_bot`。不要携带 Cookie、登录令牌或浏览器来源头。请求最大 64 KiB。

| 渠道 | 入站事件 | 出站的 body |
| --- | --- | --- |
| 企业微信 | [智能机器人](https://github.com/WecomTeam/aibot-node-sdk) 的 `aibot_msg_callback`，校验 `aibotid` 和 `single` | `chatid` 为配对成员，`markdown.content` 为已转义的通知 |
| 钉钉 | [单聊事件](https://opensource.dingtalk.com/developerpedia/docs/learn/bot/message/) 的消息对象，校验 `robotCode`、两个企业标识和 `senderStaffId` | [单聊发送](https://open.dingtalk.com/document/orgapp/chatbots-send-one-on-one-chat-messages-in-batches) 中的单成员 `userIds`、`sampleText` 和 `msgParam` |
| 飞书 | `im.message.receive_v1`、`p2p`，应用和两个租户标识匹配，发送者为 `user` | [发送文本](https://open.feishu.cn/document/uAjLw4CM/ukTMukTMukTM/reference/im-v1/message/create?lang=en-US) 的 `receive_id` 为成员 `open_id` |

- 每次递交使用唯一 `Webhook-Id`，格式为 `im-空间号-别名-32位小写十六进制随机数`。`Webhook-Timestamp` 为 Unix 秒，允许偏差 300 秒。`Webhook-Signature` 为 `v1,` 加 HMAC-SHA256 标准 Base64，签名输入是 ID、点号、时间戳、点号和原始字节。机器时间需同步。
- 使用原始消息事件编号去重。同事件同内容重发返回成功，同编号改动正文或发送人返回 409。无效签名、未经许可的群聊、未绑定账号和越权均不创建任务。配对阶段不会将配对码交给员工或触发器。
- 回传签名用另一把密钥。网关调用 `relay.Decode(outKey, spaceID, network, appID, headers, raw)` 后再校验 `recipient` 和原生 `body` 中的唯一收件人一致。用 `Webhook-Id` 持久化去重，可靠入队后返回 2xx。网络错误、408、429 和 5xx 最多自动重试四次。用户可在 24 小时内手动重投失败记录，使用原投递编号。消息被网关接收不代表终端已读。
- [测试发送端](../scripts/qa_channels.py) 和 [接收端](../scripts/contract/channels.go) 有三种最小载荷及签名验证示例。`make contracts` 使用隔离 HTTPS 网关与合成数据，`make extension-test` 验证浏览器申请配对、确认和解绑，均不使用实际企业账号。


## 连续问答和群组

勾选连续追问后，问数和对话沿用同一配对、同一会话范围内上次成功的运行。发送 `/new` 重置当前会话，`/model 12` 切换到员工已授权的文本模型并重新开始，`/help` 查看命令。权限或数据版本变化时须重新确认。不同人的历史不会合并。

只有在服务配置内登记 `"rooms": ["approvedRoom"]`、角色具备 `ai:channel:group` 且成员配对时主动允许，方可接收群内提问。网关应校验原厂的发送者及其当前群成员资格，分别保留企微 `body.chatid`、钉钉 `conversationId` 或飞书 `event.message.chat_id`。必须先私聊绑定。回复只发给提问人的私聊，群内不显示金额、审批票据和报告，不触发私聊自动化。

## 报告与审批

配对时选择接收报告需要 `ai:channel:report` 和 `ai:flow:receive`。内网中继校验签名后将 `card.kind=report` 的链接私发给指定账号。链接只带空间和运行编号，打开仍需登录并复核当前授权。每名收件人读取自己的重算结果。网关应按 Webhook-Id 幂等处理重试。

配对时选择接收审批需要 `ai:channel:review` 和 `ai:flow:review`。只有符合流程复核条件的人收到 `review` 卡片。网关将 `card.ticket` 保留在服务端，不放进链接或日志。确认原厂回调确为当前成员操作后，向 `POST /api/channels/decision/{alias}` 发送签名 JSON。字段为 `appId`、`tenant`、`sender`、`ticket`、`decision`（`approve` 或 `reject`）和 `reason`（1 至 240 字）。签名和入站时间窗沿用消息接口，不能带登录 Cookie。票据绑定具体配对和流程，流程创建 24 小时后失效。重复提交相同审批返回成功，改动结果或已有其他人完成审批返回冲突。网关不支持交互卡片时，使用登录后审批的链接。

## 直连内网长连接

不配置 `native` 时，原有中继保持原行为。也可在 `channels` 下增加独立的应用和私有 WSS 地址。下方示例三个能力均为可选项，语音引用已有 `media` 别名和已发布的音色。请替换所有示例值并将配置保留在内网密钥目录。

```json
{
  "intranet": {
    "network": "feishu",
    "name": "办公助手",
    "appId": "cli_example",
    "tenant": "corp",
    "endpoint": "https://im.intra.example",
    "allowAnswers": true,
    "minRole": "manager",
    "native": {
      "socket": "wss://stream.intra.example/events",
      "secret": "替换为专有化应用密钥",
      "media": true,
      "stt": "speech_in",
      "tts": "speech_out",
      "voice": "qing",
      "calendars": {"团队周历":"calendar_id"},
      "documents": {"交接手册":"document_id"},
      "writable": ["交接手册"]
    }
  }
}
```

- 企微与钉钉仅填写 `native.socket` 和 `native.secret`。企微使用机器人 ID 和密钥订阅，钉钉使用企业应用标识和密钥。不要同时提供签名中继密钥。飞书和钉钉的发现结果须符合 WSS 主机、端口和配置的路径。所有目标均检查内网解析结果和证书，端点不得转发至公网。
- 仅工作空间主节点维持连接。消息渠道页点刷新查看状态、最近通信和重连次数。重连退避从 2 秒增加至 30 秒。每个机器人按消息 ID 去重。超时结果请先核对收件端，特别是没有原厂去重凭据的接口。原有报告、审批回调只走签名中继。
- 飞书绑定普通对话技能后，可单独选择私聊附件、语音和进度卡片。附件及语音需要 `ai:channel:media` 和员工附件权限，最多 3 MiB 一条。语音需要回传答案、多媒体查看、生成及导出权限。转写不能作为绑定码、控制命令或自动化事件。语音任务计入个人额度和保留期限。WAV 或 MP3 以文件发送，Opus 可发送为语音。解绑使关联作品停止开放。只分段更新已核验的结果，不把推理过程或未经授权的增量文本发往聊天端。
- 日历、文档读取和文档追加各需 `ai:channel:calendar`、`ai:channel:document` 和 `ai:channel:append`。同时限制服务别名、成员、空间与绑定。管理员应为机器人设置最小可见范围，按授权人群拆分机器人。服务使用应用身份，不能推断成员在供应商系统的权限。日历最长查询 31 天，返回前 100 条。文档仅读取和末尾追加纯文本。每次写入都要预览，凭据有效 3 分钟，绑定账号版本、文档版本和正文，仅可用一次。结果不明时先检查原文。
- 在隔离环境执行 `make contracts`，验证强制断线、回调重放、倒序分片、卡片更新、语音、文档冲突和撤权。该测试使用内网模拟端。上线前还须由企业按自身专有化版本实测事件、证书、应用权限和回传格式。

协议依据可查阅[企业微信官方智能机器人 SDK](https://github.com/WecomTeam/aibot-node-sdk)、[钉钉 Stream 协议](https://opensource.dingtalk.com/developerpedia/docs/learn/stream/protocol/)、[飞书长连接实现](https://github.com/larksuite/oapi-sdk-go/tree/v3_main/ws)、[飞书消息卡片更新](https://open.feishu.cn/document/server-docs/im-v1/message-card/patch)、[日历接口](https://github.com/larksuite/oapi-sdk-go/blob/v3_main/service/calendar/v4/resource.go)和[文档接口](https://github.com/larksuite/oapi-sdk-go/blob/v3_main/service/docx/v1/resource.go)。这些地址仅作开发参考，运行时不请求。
