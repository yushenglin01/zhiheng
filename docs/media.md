# 多媒体与办公文件

## 操作入口

- 在「智能中心 → 多媒体」选择内网服务，填写指令或上传本地素材并确认。默认不配置生成服务，不会访问公网或在无服务时产生演示作品。
- 在数字员工成功的文本回复下选择「创作与作品」。可以点击「填入本条回复」再修改，只有提交的指令和选中的文件会发往内网服务。作品关联原消息，归档会话可回看，回退隐藏、移入回收站、依赖或授权版本变更会阻止读取。
- 点击「作为对话附件」可以把所选作品加入当前会话草稿。需有员工附件权限、模型及备用模型均允许该类型、单个文件不超过 3 MiB。发送前再次确认。GLB 不作为模型附件。
- 工作流报告的 Word、Excel 和可编辑 PowerPoint 使用业务数据直接生成，无需媒体模型。见[工作流](workflows.md)。办公附件解析见[会话](threads.md)。

## 在会话中创作和说话

给使用者授予对话员工、媒体查看与生成权限。启用「本轮创作」还需要 `ai:media:chat`，预览、下载和语音播放需要 `ai:media:export`。发布前请在测试空间核验员工可访问的材料与语音、图像服务的保密范围。

- 发送前选择「本轮创作」和服务并确认。本轮先由员工拟稿，随后用回答生成作品。图片编辑另需本轮原图。审批、额度或权限检查未通过时查看卡片状态。作品与原消息绑定，切换会话后从历史记录重新打开。重复提交同一请求不会重复生成。
- 配置 `stt` 转写和带音色列表的 `tts` 朗读服务后，在对话输入区展开「语音」。按住说话或按住空格，松开后转写到草稿。浏览器需要安全上下文、AudioWorklet 和使用麦克风的许可。每段录音最长 45 秒，提交为单声道 16 kHz、16 位 WAV。选择「试听音色」或「朗读回答」只需朗读服务，单次朗读确认不授权录音。
- 连续对话需要单独确认。适用于无需审核、没有待发草稿或附件的普通对话。停顿约 1.35 秒会结束本轮收音，自动转写、提问、朗读后再开启下一轮。语音识别结果以斜杠开头时留作草稿。长时间静音、切到后台或按 Esc 会停止。浏览器限制自动播放时手动点播放。停止收音不会撤销已经提交的请求。
- 每次转写和朗读都会产生个人多媒体任务，按同一规则消耗额度并保留结果。对话内容和音频只允许在已批准的内网服务中处理。正式启用前检查内网服务自身的日志与保留策略。

## 内网服务

在受控部署的 `secrets/services.json` 合并 `media` 对象。示例中的凭据为占位符，部署前替换为内网网关的专用凭据。每个别名对应一种能力，允许同时配置多个同类模型。服务端只从配置读取凭据，禁止将整个文件提交版本库。内网 HTTPS 证书应受容器信任，服务端出网规则应只开放实际网关和所需依赖。内网网关及其模型也必须关闭外部下载、遥测和公网转发。

```json
{
  "media": {
    "illustrate": {
      "name": "图像工作站",
      "protocol": "openai",
      "kind": "image",
      "endpoint": "https://inference.internal/v1",
      "model": "warehouse-image",
      "key": "REPLACE_WITH_INTERNAL_SECRET",
      "daily": 12,
      "departments": ["华东运营"],
      "minRole": "member"
    },
    "narrate": {
      "name": "配音工作站",
      "protocol": "openai",
      "kind": "tts",
      "endpoint": "https://speech.internal/v1",
      "model": "warehouse-tts",
      "key": "REPLACE_WITH_INTERNAL_SECRET",
      "voices": ["qing"]
    }
  }
}
```

| 协议 | kind | 调用及产物 |
|---|---|---|
| openai | image | POST images/generations，读取单张 b64_json，PNG 或 JPEG |
| openai | edit | POST images/edits，multipart 上传单张本地 PNG 或 JPEG |
| openai | tts | POST audio/speech，限定已配置的声音标识，要求 WAV，兼容 MP3 |
| openai | stt | POST audio/transcriptions，单份 WAV 或 MP3，返回 JSON 的 text |
| comfyui | image、music、video、model3d | 固定的 API 工作流，输出单份 PNG/JPEG、WAV/MP3、MP4 或自包含 GLB 2.0 |

旧版兼容图像模型如需主动指定 response_format 为 b64_json，可配置 `"b64":true`。不会跟随下载 URL。对合成语音应向接收者明确标识其为 AI 生成。

### ComfyUI

操作员预先安装内网模型与审核过的节点，导出 API 格式的完整图。下面的字段表示一条视频路由的配置结构。合并时将 `graph` 替换为实际导出的整张图，并按图调整输入节点、输出节点及字段。普通用户只能替换单个字符串输入，不能传入图、节点、文件路径或下载地址。

```json
{
  "video_desk": {
    "name": "短片工作站",
    "protocol": "comfyui",
    "kind": "video",
    "endpoint": "https://render.internal",
    "key": "REPLACE_WITH_INTERNAL_SECRET",
    "graph": {},
    "inputNode": "6",
    "inputKey": "text",
    "outputNode": "31",
    "filesKey": "gifs",
    "daily": 4
  }
}
```

空图会被配置校验拒绝。服务须由内网网关验证 Bearer 凭据。按 [ComfyUI 路由](https://docs.comfy.org/development/comfyui-server/comms_routes) 请求 `/prompt`，保存服务任务号，在 `/history/{id}` 读取 `outputs[outputNode][filesKey]`，再从同一服务的 `/view` 读取单个 output 文件。每次调用最长 110 秒，轮询最长 30 分钟。不同节点的输出元数据不同，接入前必须使用本地样例确认。GLB 只接受内置单个二进制缓冲区，无外链、无扩展。浏览器只显示首个普通三角网格的线框抽样，下载文件保留原场景。音视频容器的结构检查不保证每种编码都能在当前浏览器播放。

## 权限、留存与恢复

- 页面、生成和取消、预览和下载、删除分别使用 `ai:media:view`、`ai:media:generate`、`ai:media:export`、`ai:media:remove`。管理员也不能借用他人身份读取作品。按服务设置最低角色和允许部门，管理员可跨部门选服务。配置更改使关联旧请求不可继续读取，轮换前按组织流程导出需保留的作品。
- 个人作品保留 14 天，素材仅在处理期间保存。成功、失败、取消或中断后清除输入。删除和过期会清除作品二进制、提示词与输入名称，保留状态、请求标识和最少审计信息。网关本身的缓存、历史、数据库备份及已导出副本按各自保留策略清理。
- 同一用户最多 4 个未完成任务。默认每服务每人滚动 24 小时 20 次，最多配置 500 次。排队时按每份 32 MiB 预留，个人总上限 512 MiB。失败、取消和删除仍计入当天请求。实际生成由有主节点租约的后台消费者串行提交。
- 相同请求键和内容只入队一次。服务确认后的异步任务可恢复轮询。无法判定是否已提交时记录「待核对」，不自动重复发送。取消停止平台接收，不能保证外部工作站释放 GPU。禁止用全局中断操作取消他人任务。
- 在隔离开发环境运行 `make contracts` 验证合成图像、音频、视频、模型、外链拒绝、跨账号拒绝和应用重启。`make browser` 额外验证界面。验收真实设备仍需企业提供模型、配置图、证书和凭据，独立确认画质、可播放性、吞吐与删除策略。
