// Package access owns the server-side permission registry. Routes, grants and
// button visibility refer to the same codes. Unknown codes are never allowed.
package access

import (
	"slices"
	"strings"
	"zhiheng/internal/core"
)

type Permission struct {
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Requires []string `json:"requires,omitempty"`
}
type Page struct {
	Key        string       `json:"key"`
	Name       string       `json:"name"`
	Path       string       `json:"path"`
	Permission string       `json:"permission"`
	Actions    []Permission `json:"actions"`
}

func action(code, title string, deps ...string) Permission { return Permission{code, title, deps} }
func page(key, name, code string, actions ...Permission) Page {
	path := "/" + key
	if key == "overview" {
		path = "/"
	}
	return Page{key, name, path, code, actions}
}

var Pages = []Page{
	page("overview", "经营概览", "bi:overview:view"),
	page("ask", "智能问数", "bi:ask:execute", action("bi:chat:delete", "删除会话")),
	page("explore", "数据探索", "bi:query:execute", action("bi:pivot:execute", "透视分析"), action("bi:query:export", "导出 CSV")),
	page("cards", "我的看板", "bi:card:view", action("bi:card:create", "固定到看板"), action("bi:card:update", "调整顺序"), action("bi:card:delete", "删除看板卡片")),
	page("reports", "自动报表", "bi:report:view", action("bi:report:create", "新建报表"), action("bi:report:update", "修改计划"), action("bi:report:run", "手动运行"), action("bi:report:send", "发送给部门同事"), action("bi:report:retry", "重试投递")),
	page("tasks", "协作任务", "task:task:view", action("task:task:create", "发起任务"), action("task:task:submit", "提交结果"), action("task:task:review", "验收与退回"), action("task:task:cancel", "取消任务"), action("task:task:archive", "归档到知识库", "task:task:review", "knowledge:document:create")),
	page("knowledge", "知识库", "knowledge:document:view", action("knowledge:document:search", "检索知识"), action("knowledge:document:create", "新增文档"), action("knowledge:document:update", "编辑文档"), action("knowledge:document:delete", "删除文档"), action("ai:library:sync", "受控目录增量同步", "knowledge:document:create", "knowledge:document:update", "knowledge:document:delete", "knowledge:document:search"), action("ai:library:index", "维护本地检索同义词", "knowledge:document:search"), action("ai:library:collaborate", "阅读和维护获准的共建页面", "ai:library:curate", "knowledge:document:search"), action("ai:library:process", "配置知识加工与深度研究", "ai:library:curate"), action("ai:library:key", "按专题签发只读与研究密钥", "ai:library:process"), action("ai:library:share", "为本人知识库授予页面权限", "ai:library:collaborate"), action("ai:library:curate", "整理个人专题", "knowledge:document:search"), action("ai:library:push", "申请写回内网知识库", "ai:library:curate", "knowledge:document:search"), action("ai:library:approve", "复核知识写回", "ai:library:curate", "knowledge:document:search"), action("ai:library:import", "批量导入文档与页图", "knowledge:document:create"), action("ai:library:ocr", "用已授权内网视觉模型转录页面", "ai:library:import", "ai:agent:attach")),
	page("agents", "数字员工", "ai:agent:view", action("ai:agent:run", "运行数字员工"), action("ai:agent:export", "导出对话回答", "ai:agent:run"), action("ai:tool:execute", "调用已审批工具", "ai:agent:run"), action("ai:tool:web", "搜索和操作公开网页", "ai:tool:execute"), action("ai:tool:sandbox", "在沙箱运行命令与脚本", "ai:tool:execute"), action("ai:tool:project", "维护本人项目与依赖", "ai:tool:execute"), action("ai:tool:package", "运行已启用的技能脚本", "ai:tool:sandbox"), action("ai:tool:session", "使用本人网页登录会话", "ai:tool:web"), action("ai:tool:upload", "向指定站点提交项目文件", "ai:tool:web", "ai:tool:project"), action("ai:agent:evolve", "自动提炼和绑定个人技能", "ai:agent:teach"), action("ai:agent:global", "维护工作空间全局记忆", "ai:agent:memory"), action("ai:agent:create", "新建数字员工"), action("ai:agent:attach", "使用会话附件和扩展沙箱文件", "ai:agent:run"), action("ai:agent:workspace", "维护本人在员工工作区的文件", "ai:agent:run"), action("ai:agent:guide", "由内网模型推荐工具和参数", "ai:agent:run", "ai:tool:execute"), action("ai:agent:route", "转交获准内网模型识别附件", "ai:agent:attach"), action("ai:agent:teach", "提交和撤回技能经验", "ai:agent:run"), action("ai:agent:memory", "管理个人记忆", "ai:agent:run"), action("ai:agent:template", "保存和管理员工模板", "ai:agent:create", "ai:agent:update"), action("ai:agent:publish", "发布和下架组织模板", "ai:agent:template"), action("ai:agent:defaults", "维护组织默认配置", "ai:agent:create", "ai:agent:update"), action("ai:agent:update", "配置与停用"), action("ai:agent:delete", "删除未使用员工")),
	page("runs", "运行记录", "ai:run:view", action("ai:run:cancel", "取消本人运行"), action("ai:run:inspect", "全局运行概况")),
	page("teams", "协作团队", "ai:team:view", action("ai:team:memory", "维护团队共享记忆", "ai:team:run", "ai:agent:memory"), action("ai:team:manage", "管理团队与成员", "ai:agent:view"), action("ai:team:run", "发起任务和干预", "ai:agent:run"), action("ai:team:discuss", "允许成员模型阅读前置摘要", "ai:team:run")),
	page("triggers", "触发器", "ai:trigger:view", action("ai:trigger:run", "配置和启停规则"), action("ai:trigger:hook", "签发和撤销事件令牌", "ai:trigger:run"), action("ai:trigger:emit", "提交本人的业务事件", "ai:trigger:run")),
	page("content", "内容工作室", "ai:content:view",
		action("ai:content:edit", "创建和修订我的稿件"),
		action("ai:content:write", "授权内网员工辅助写作", "ai:content:edit", "ai:agent:run"),
		action("ai:content:submit", "提交审核与撤回", "ai:content:edit"),
		action("ai:content:schedule", "设置发布时间", "ai:content:submit"),
		action("ai:content:review", "复核部门稿件和下架"),
		action("ai:content:workspace", "申请或复核全空间发布"),
		action("ai:content:export", "导出已发布的图文和卡片素材"),
		action("ai:content:policy", "维护组织禁用词")),
	page("media", "多媒体", "ai:media:view", action("ai:media:generate", "新建和取消生成任务"), action("ai:media:chat", "本轮对话调用创作工具", "ai:media:generate", "ai:agent:run"), action("ai:media:export", "预览及下载作品"), action("ai:media:remove", "清除本人的作品")),
	page("embeds", "嵌入授权", "ai:embed:view", action("ai:embed:connect", "允许在内网门户对话", "ai:agent:run"),
		action("ai:embed:files", "门户会话附件收发", "ai:embed:connect", "ai:agent:attach", "ai:agent:export"),
		action("ai:embed:tool", "在门户申请工具调用", "ai:embed:connect", "ai:tool:execute"),
		action("ai:embed:review", "处理门户工具审批", "ai:embed:tool", "ai:review:decide")),
	page("channels", "消息渠道", "ai:channel:view", action("ai:channel:link", "绑定私聊机器人", "ai:agent:run"), action("ai:channel:reply", "允许经内网中继返回答案", "ai:channel:link"), action("ai:channel:signal", "允许私聊触发本人规则", "ai:channel:link", "ai:trigger:emit"),
		action("ai:channel:media", "接收私聊附件及语音", "ai:channel:link", "ai:agent:attach"),
		action("ai:channel:calendar", "查询授权飞书日历", "ai:channel:link"),
		action("ai:channel:document", "读取授权飞书文档", "ai:channel:link"),
		action("ai:channel:append", "确认追加飞书文档", "ai:channel:document"),
		action("ai:channel:group", "接收获准群内提问", "ai:channel:link"),
		action("ai:channel:report", "接收内网报告链接", "ai:channel:link", "ai:flow:receive"),
		action("ai:channel:review", "通过内网卡片审批", "ai:channel:link", "ai:flow:review")),
	page("developer", "开发者中心", "ai:developer:view", action("ai:developer:docs", "查看接口规范"), action("ai:developer:try", "在线调试接口", "ai:developer:docs", "ai:developer:issue"), action("ai:developer:issue", "签发本人接口令牌"), action("ai:developer:hook", "管理本人出站通知")),
	page("plans", "自主规划", "ai:plan:view", action("ai:plan:inspect", "查看授权范围内的计划进度与阻塞节点", "ai:agent:view"), action("ai:plan:run", "授权候选动作与派工", "ai:agent:run"), action("ai:plan:discuss", "允许规划模型读取经过核验的结果摘要", "ai:plan:run")),
	page("goals", "持续目标", "ai:goal:view", action("ai:goal:run", "创建和管理本人目标", "ai:agent:run"), action("ai:goal:discuss", "模型使用前序验收结果", "ai:goal:run")),
	page("workflows", "工作流", "ai:flow:view",
		action("ai:flow:edit", "新建与编辑", "ai:agent:run"),
		action("ai:flow:publish", "发布与停用", "ai:flow:edit"),
		action("ai:flow:run", "运行和取消", "ai:agent:run"),
		action("ai:flow:review", "复核工作流"),
		action("ai:flow:export", "导出报告（含指标时还需导出 CSV）", "ai:agent:run"),
		action("ai:flow:send", "发起投递", "ai:flow:run"),
		action("ai:flow:receive", "接收并重算", "ai:agent:run"),
		action("ai:flow:schedule", "设置定时任务", "ai:flow:publish", "ai:flow:run"),
		action("ai:flow:hook", "管理触发令牌", "ai:flow:publish", "ai:flow:run")),
	page("runtime", "运行监控", "ai:runtime:view", action("ai:runtime:rollout", "管理功能灰度"), action("ai:runtime:observe", "配置内网追踪"), action("ai:runtime:diagnose", "诊断内网服务", "ai:model:view", "ai:tool:view"), action("ai:runtime:trace", "回放运行事件"), action("ai:runtime:cost", "查看和导出模型成本"), action("ai:runtime:cancel", "请求停止运行"), action("ai:runtime:recover", "强制回收超时任务", "ai:runtime:cancel"), action("ai:runtime:operations", "导出工作空间运营统计", "ai:runtime:cost"), action("ai:runtime:transcript", "在运营报告中读取获准文本", "ai:runtime:operations"), action("ai:runtime:decisions", "管理工作空间决策试算与启用")),
	page("reviews", "审批中心", "ai:review:view", action("ai:review:decide", "批准与驳回"), action("ai:review:grant", "签发和撤销只读工具授权", "ai:review:decide")),
	page("skills", "技能管理", "ai:skill:view", action("ai:skill:public", "访问公共技能市场"), action("ai:skill:govern", "锁定、预演与恢复整批技能", "ai:skill:update"), action("ai:skill:suggest", "提交技能修改与创建建议"), action("ai:skill:derive", "从本人会话提炼候选技能", "ai:skill:suggest", "ai:agent:run"), action("ai:skill:credential", "管理技能凭据引用", "ai:skill:update", "ai:tool:view"), action("ai:skill:create", "新建技能"), action("ai:skill:update", "配置与停用"), action("ai:skill:publish", "发布和下架市场技能", "ai:skill:update"), action("ai:skill:review", "审核技能经验", "ai:skill:update"), action("ai:skill:delete", "删除未使用技能")),
	page("tools", "工具管理", "ai:tool:view", action("ai:tool:connections", "接入与更新内网工具和扩展", "ai:tool:update", "ai:tool:test"), action("ai:tool:create", "登记工具"), action("ai:tool:update", "配置与停用"), action("ai:tool:delete", "删除未使用工具"), action("ai:tool:test", "校验服务与参数"), action("ai:tool:policy", "预览及发布工具限制", "ai:tool:update")),
	page("models", "模型管理", "ai:model:view", action("ai:model:connections", "接入和停用获准模型服务", "ai:model:update", "ai:model:test"), action("ai:model:create", "新增模型"), action("ai:model:update", "配置与停用"), action("ai:model:delete", "删除未使用模型"), action("ai:model:pricing", "维护内网服务单价", "ai:model:update"), action("ai:model:test", "测试模型")),
	page("sources", "数据源", "data:source:view", action("data:connection:view", "查看连接"), action("data:connection:create", "新增连接", "data:connection:view"), action("data:connection:update", "维护连接", "data:connection:view"), action("data:source:preview", "预览原始数据"), action("data:source:create", "新增数据源", "data:source:preview"), action("data:source:refresh", "刷新快照"), action("data:source:schedule", "定时刷新", "data:source:refresh")),
	page("metrics", "指标模型", "data:metric:view", action("data:metric:draft", "保存草稿"), action("data:metric:publish", "发布已保存口径"), action("data:metric:security", "修改映射与可见范围"), action("data:metric:rollback", "回退版本")),
	page("people", "用户管理", "system:user:view", action("system:user:create", "新增用户"), action("system:user:update", "编辑资料"), action("system:user:grant", "分配角色与范围"), action("system:user:reset", "重置密码"), action("system:user:status", "停用与启用"), action("system:user:delete", "归档与恢复")),
	page("roles", "角色管理", "system:role:view", action("system:role:create", "新增角色"), action("system:role:update", "编辑及停用角色"), action("system:role:grant", "功能与数据授权"), action("system:role:delete", "删除未分配角色")),
	page("menus", "菜单管理", "system:menu:view", action("system:menu:update", "配置导航与分组")),
	page("departments", "部门管理", "system:department:view", action("system:department:create", "新增部门"), action("system:department:update", "编辑与调整层级"), action("system:department:delete", "删除空部门")),
	page("positions", "岗位管理", "system:position:view", action("system:position:create", "新增岗位"), action("system:position:update", "编辑岗位"), action("system:position:delete", "删除空岗位")),
	page("policies", "数据权限", "system:policy:view", action("system:policy:preview", "查看用户有效权限")),
	page("sessions", "在线会话", "system:session:view", action("system:session:revoke", "下线账号会话")),
	page("logins", "登录日志", "system:login:view"),
	page("audit", "审计日志", "system:audit:view"),
	page("operations", "运行状态", "system:operation:view"),
	page("settings", "系统配置", "system:setting:view", action("system:setting:update", "修改站点配置")),
}

// Dependencies are explicit in the grant editor and validated again on save.
// Query is the common read API behind overview, cards, reports and tasks.
func Dependencies(code string) []string {
	var deps []string
	for _, p := range Pages {
		if p.Permission == code {
			switch p.Key {
			case "overview", "ask", "cards", "reports", "tasks":
				deps = append(deps, "bi:query:execute")
			}
			return deps
		}
		for _, a := range p.Actions {
			if a.Code == code {
				if code == "system:user:create" {
					return []string{p.Permission, "system:user:grant"}
				}
				return append([]string{p.Permission}, a.Requires...)
			}
		}
	}
	return nil
}
func AllCodes() []string {
	var out []string
	for _, p := range Pages {
		out = append(out, p.Permission)
		for _, a := range p.Actions {
			out = append(out, a.Code)
		}
	}
	return out
}
func ValidateCodes(codes []string) error {
	known := AllCodes()
	seen := map[string]bool{}
	for _, code := range codes {
		if !slices.Contains(known, code) || seen[code] {
			return core.Bad("权限码不存在或重复")
		}
		seen[code] = true
		for _, dep := range Dependencies(code) {
			if !slices.Contains(codes, dep) {
				return core.Bad("缺少依赖权限 " + dep)
			}
		}
	}
	return nil
}
func Builtin(code string) core.Grant {
	g := core.Grant{Code: code, Scope: "department", Clearance: code}
	if code == "admin" {
		g.Scope = "all"
		g.Codes = AllCodes()
		return g
	}
	if code != "member" && code != "manager" {
		return core.Grant{}
	}
	for _, v := range AllCodes() {
		if strings.HasPrefix(v, "system:") || strings.HasPrefix(v, "data:") || strings.HasPrefix(v, "ai:") {
			continue
		}
		if code == "member" && slices.Contains([]string{"bi:query:export", "bi:report:send", "task:task:archive", "knowledge:document:create", "knowledge:document:update", "knowledge:document:delete"}, v) {
			continue
		}
		g.Codes = append(g.Codes, v)
	}
	return g
}
func HasAny(u core.Actor, codes string) bool {
	for _, code := range strings.Split(codes, "|") {
		if u.Can(code) {
			return true
		}
	}
	return false
}
