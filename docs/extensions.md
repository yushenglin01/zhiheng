# 受控扩展与文件沙箱

适用于离线文本处理和编码代理。平台使用 [ACP v1](https://agentclientprotocol.com/protocol/v1/initialization) 作为客户端，也提供独立的 Go 插件 SDK。外部代码需由运维评审、编译并登记。个人令牌不能直接调用扩展。普通用户无法设置可执行程序、环境变量、主机路径、网络地址或任意命令。

本文介绍 ACP 与 WASI。要在独立配对执行器上运行逐次审批的 Shell、Python 或网页操作，见[联网工具与脚本沙箱](action-tools.md)。

## 操作

1. 在「工具管理」查看可接入的扩展。授权管理员可点「创建扩展员工」，同一事务创建工具、技能和需复核的员工。需要同一角色授予 `ai:tool:create`、`ai:skill:create` 和不限制员工编号的 `ai:agent:create`。已有同名项时整次创建回滚。也可按原有入口分别登记并绑定。校验服务只验证握手。
2. 给使用者配置员工可见、运行和 `ai:tool:execute`。需要文件时在同一角色增加 `ai:agent:attach` 并允许该员工。员工、工具和服务仍受空间与部门限制。其他空间在 `workspaces` 对应配置中显式添加 `"extensions":["inspector"]`，MCP 列表不能替代此授权。
3. 在「数字员工」选择扩展员工。「文件沙箱」可编辑或导入 UTF-8 文本。每次最多 6 份输入，正文合计 12 KiB，编码后参数 16 KiB。路径使用相对路径并以 / 分层，不接受隐藏文件、上级路径、绝对路径和二进制。勾选生成副本才允许写入输出。仅交付当前任务手动选择的文件，完整参数作为复核依据保存在运行记录中，切勿输入密钥。
4. 另一位具备审批权限的用户在「审批中心」核对问题、参数、文件和写入授权。批准后重查使用者授权与服务版本。输出最多 10 份，正文合计 64 KiB。发起人预览并下载纯文本副本。虚拟目录随本次进程结束销毁，平台不覆盖宿主文件。下一次需重新选择文件和授权。申请人可以取消任务。

## 插件开发

参考 `sdk/plugin/plugin.go`、`cmd/textplugin/main.go`。只需实现 `func(plugin.Request) (plugin.Result, error)` 并调用 `plugin.Main`。每个进程接受一次初始化和一次调用，使用带换行分帧的 JSON-RPC 2.0，协议名 `zhiheng.plugin.v1`。输入包含 input、files 和 writable。返回 text 以及可选的 files，文件由 path 和 content 组成。标准输出仅用于协议，错误不应包含业务数据。

在受控编译机使用以下命令，产物只交付内网运维。源码仓库不存放二进制工具。

```sh
mkdir -p tools
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -trimpath -o tools/text_inspector.wasm ./cmd/textplugin
sha256sum tools/text_inspector.wasm
```

将 `tools/text_inspector.wasm` 以只读方式挂载到应用容器的 `/opt/zhiheng/tools/text_inspector.wasm`。在 `secrets/services.json` 声明以下配置，替换 digest 为本次校验值。模块名和版本必须与插件握手一致。每次启动前核验文件摘要，最大模块 16 MiB。子进程使用 [wazero](https://pkg.go.dev/github.com/tetratelabs/wazero) 的 WASI 接口，最多 64 MiB 线性内存，不提供宿主环境、目录、命令或网络套接字。所有空间合计最多并发 3 个扩展任务。默认超时 30 秒，最多 45 秒。

```json
{
  "extensions": {
    "inspector": {
      "protocol": "plugin",
      "module": "text_inspector",
      "version": "1.0.0",
      "name": "文本检查员",
      "readFiles": true,
      "writeFiles": true,
      "timeout": 35,
      "digest": "<64 位小写十六进制摘要>",
      "keywords": ["统计行数"],
      "departments": ["华东运营"],
      "minRole": "member"
    }
  }
}
```

## ACP v1

使用 `protocol` 为 `acp` 的清单条目。WASI 模块复用上述挂载方式。平台按 [标准输入输出传输](https://agentclientprotocol.com/protocol/v1/transports) 完成 initialize、session/new 和 session/prompt。每次请求使用新进程、空 MCP 清单、独立的虚拟工作目录 `/workspace`。消息只收集 [agent_message_chunk](https://agentclientprotocol.com/protocol/v1/prompt-turn) 的文本，正常完成要求 end_turn。按本次勾选的范围处理 [fs/read_text_file 和 fs/write_text_file](https://agentclientprotocol.com/protocol/v1/file-system)。未声明的权限请求和终端操作被拒绝。进程中断、超时、非完成状态均不自动重发。用户需核对后再提交。

## 独立 Linux 编码代理

若代理无法编译为 WASI，可使用单独的、经过审核的 Linux amd64 容器。宿主通过私有 Unix 套接字转接标准流。本方案仅适配能在隔离环境离线运行的 ACP 进程，不能直接代替依赖公网账户或云模型的 CLI。浏览器和代理均不接触平台数据库登录凭据。

1. 在受控编译机将 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o tools/acpbridge ./cmd/acpbridge` 的产物和固定入口的、经审查的离线代理 `tools/agent` 设为仅执行所需的权限。代理须能无参数启动并直接处理 ACP 标准流，推荐静态构建。锁定容器镜像及全部依赖版本，核对摘要，独立保存审批记录。
2. 参考[独立容器示例](acp.compose.yaml)合并到专用测试安装的覆盖配置。代理只能看到桥接程序、只读可执行文件、私有进程目录和专用 IPC 卷。不要挂载宿主目录、平台 secrets、业务数据库或 Docker 套接字。独立容器必须禁网、非 root、只读根文件系统并启用资源上限。原生程序属于运维信任边界。协议层的权限拒绝不能约束程序本身的系统调用。
3. 清单中删除 module，设置 `"socket":"native"`、`"protocol":"acp"`，digest 取只读挂载的 agent 文件摘要。别名固定对应 `/run/zhiheng/acp/native.sock`。每次连接先核对进程服务声明的摘要，专用卷仅允许同 UID 的平台和该代理访问。每个实例串行服务，每轮独立进程组和临时目录。升级时替换容器并复核服务清单。
4. 在隔离环境运行 `make contracts` 验证独立禁网代理、WASI、超时、分片与越权拒绝。`make extension-test` 验证双账号浏览器审批和下载。测试程序使用 `scripts/acp` 的本地协议对端，真实厂商代理需使用其内网版本逐一验收。
