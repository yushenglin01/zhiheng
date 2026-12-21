# 内网模型、计价与回放

## 模型接入

所有模型与凭证只在运维管理的服务文件登记。应用不连接供应商公网或代理，不自动发现网段。只允许内网或环回地址，拒绝重定向。企业部署应配置可信内网 TLS、独立凭证、网络出口策略和应用日志权限。服务名称与接口地址应避免携带敏感信息。

以下为合成示例。将模型条目合并到现有服务配置的 models 中，不要覆盖其他服务。

```json
{
 "models": {
  "office": {
   "endpoint": "https://model.intra/v1",
   "key": "由运维配置",
   "name": "writer",
   "protocol": "openai",
   "allowedModels": ["writer-small"],
   "discover": true,
   "stream": true,
   "knowledgeAnswers": false,
   "dailyRequests": 300,
   "dailyOutputTokens": 500000,
   "concurrency": 2,
   "outputLimit": 2048,
   "contextLimit": 32768,
   "modalities": ["image"],
   "price": {"inputFenPerMillion": 500, "outputFenPerMillion": 2000}
  }
 }
}
```

| protocol | 应用追加的请求路径 | 模型发现 |
| --- | --- | --- |
| openai 或留空 | /chat/completions | /models |
| anthropic | /messages | /models |
| gemini | /models/{模型}:generateContent 或 :streamGenerateContent | /models |
| dashscope | /services/aigc/text-generation/generation | 内网网关需提供 /models |
| ollama | /api/chat | /api/tags |

模型管理页仅显示获准别名、模型名、模态和限额。启用 discover 后可手动查看服务目录与允许清单的交集。访问目录必须有模型测试权限。主备服务均会校验可选生成参数。温度、Top P 与输出上限作用于文本生成，问数与摘录保持独立。contextLimit 非零时，发送前以消息 UTF-8 字节、附件大小和最大输出做保守估算，不能替代模型自身的 Token 约束。对话采用协议原生流式传输，非文本动作不会自动执行。流中断时不拼接其他服务的结果。

## 计价与监控

具有 ai:model:pricing 的管理员可覆盖服务参考单价。单价是每百万 Token 的人民币分。取消覆盖则沿用运维单价。计费采用输入和输出的实际计数及调用开始时的价格，按北京自然日统计，主备尝试分别计算。报表仅供内网成本分摊，不处理外部结算、折扣或缓存阶梯价。明确配置零元表示免费，缺少任一用量或价格表示无法核算。由 ai:runtime:cost 授权查看、筛选和导出最近指定的最多 93 天数据。

ai:runtime:trace 允许按员工范围回放阶段和每次调用。本人可在运行结果回放，管理员只能查看已授权员工的运行元数据。只读导出不重试查询。历史旧运行没有完整事件时仅展示快照。运行超时 80 秒，未写入完成状态的执行和计数超过 5 分钟后回收，保留未知输出的额度占用。事件与使用量不存业务正文、模型推理或凭证。

## 模型池与服务诊断

登录运行监控，选择「服务诊断」。查看需具备 `ai:runtime:diagnose`、模型查看和工具查看。重新检查还需模型测试和工具测试。模型服务的检查在启动、模型配置保存后以及每 5 分钟进行，外部部署配置更新后以该实例加载生效的配置为准。启用目录发现的服务使用内网目录接口，其他服务用 HEAD 检查指定协议的入口。整个过程不发送业务数据，也不进行推理。

可达只证明网络或协议入口应答，405 不证明模型可以推理。使用模型管理的「测试」验证真实推理并计入服务用量。429 会标记 30 秒冷却，探测失败的服务暂停分配，恢复后可以再选。鉴权被拒绝时不切换备用模型。历史检查不保存地址、密钥和响应正文。人工复查也会检查当前启用的 MCP 绑定，执行声明校验，不实际调用工具。
