package server

import (
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// A crew receives references to explicitly chosen resources. The model can
// choose operations but cannot select a different profile, project or script.
type crewAssets struct {
	Project     string `json:"project,omitempty"`
	Packages    string `json:"packages,omitempty"`
	Script      string `json:"script,omitempty"`
	Profile     string `json:"profile,omitempty"`
	Upload      string `json:"upload,omitempty"`
	Destination string `json:"destination,omitempty"`
}

func (c *crewPolicy) permitAssets(tx *gorm.DB, u core.Actor) error {
	if c.Assets == nil {
		return nil
	}
	x := *c.Assets
	lab, web := c.skill("sandbox").Workspace, c.skill("browser").Workspace
	who, e := delegatedIdentity(u, 0, "ai:team:run")
	if e != nil {
		return e
	}
	if x.Project != "" {
		if lab == nil && x.Upload == "" {
			return core.Bad("请选择项目执行员或允许上传文件的网页工具")
		}
		if !agentAllowed(who, 0, "ai:tool:project") {
			return core.Denied
		}
		if _, e := lookupProject(tx, u.ID, x.Project); e != nil {
			return e
		}
	}
	if x.Packages != "" || x.Script != "" || lab != nil && x.Project != "" {
		if lab == nil {
			return core.Bad("请选择支持项目的沙箱工具")
		}
		args := obj{"language": "python", "code": "pass"}
		if x.Script != "" {
			args = obj{"script": x.Script}
		}
		if x.Project != "" {
			args["project"] = x.Project
		}
		if x.Packages != "" {
			args["packages"] = x.Packages
		}
		ext := config.Extension{Protocol: "sandbox", Workspace: lab}
		if e := ext.ValidateAction(args); e != nil {
			return e
		}
		if _, _, e := labInput(tx, who, 0, &ext, args, false); e != nil {
			return e
		}
	}
	if x.Profile != "" || x.Upload != "" || x.Destination != "" {
		if web == nil {
			return core.Bad("请选择支持跨站的浏览器")
		}
		need := []string{"ai:tool:web", "ai:tool:execute", "ai:agent:run"}
		if x.Profile != "" {
			if !config.LabName.MatchString(x.Profile) || len(web.SessionHosts) == 0 {
				return core.Bad("请核对会话名或获准的登录站点")
			}
			need = append(need, "ai:tool:session")
		}
		if x.Upload != "" || x.Destination != "" {
			if x.Project == "" || !config.LabPath(x.Upload) || !slices.Contains(web.UploadTargets, x.Destination) {
				return core.Bad("请限定上传的项目文件及获准地址")
			}
			need = append(need, "ai:tool:upload", "ai:tool:project")
		}
		if !labGrant(who, 0, need...) {
			return core.Denied
		}
	}
	return nil
}

func (c *crewPolicy) scopeOrder(v *workOrder) error {
	if len(v.Arguments) == 0 {
		return nil
	}
	var x crewAssets
	if c.Assets != nil {
		x = *c.Assets
	}
	args := v.Arguments
	fixed := func(key, val string) error {
		if actual, ok := args[key]; ok && (val == "" || actual != val) {
			return core.Bad("只能使用发起人选择的项目、依赖、会话和技能脚本")
		}
		if val != "" {
			args[key] = val
		}
		return nil
	}
	switch v.SkillID {
	case c.skill("sandbox").SkillID:
		if c.skill("sandbox").Workspace == nil {
			return nil
		}
		if e := fixed("project", x.Project); e != nil {
			return e
		}
		if e := fixed("packages", x.Packages); e != nil {
			return e
		}
		if _, ok := args["script"]; ok {
			return fixed("script", x.Script)
		}
	case c.skill("browser").SkillID:
		if c.skill("browser").Workspace == nil {
			return nil
		}
		if e := fixed("profile", x.Profile); e != nil {
			return e
		}
		project := ""
		steps, _ := args["steps"].([]any)
		for _, item := range steps {
			row, _ := item.(map[string]any)
			if row["action"] == "upload" {
				if x.Upload == "" || row["value"] != x.Upload || row["destination"] != x.Destination {
					return core.Bad("仅可上传授权的项目文件到指定站点")
				}
				project = x.Project
			}
		}
		return fixed("project", project)
	}
	return nil
}

func (c *crewPolicy) followProject(db *gorm.DB, u core.Actor, b *board) error {
	if c.Assets == nil || c.Assets.Project == "" {
		return nil
	}
	for _, s := range b.Steps {
		if s.Round == b.Planning.Round && s.Task.SkillID == c.skill("sandbox").SkillID && s.Task.Arguments["project"] == c.Assets.Project && s.State == "accepted" {
			var p labProject
			code, _, _ := strings.Cut(c.Assets.Project, "@")
			if e := db.Where("owner_id=? AND code=? AND NOT archived", u.ID, code).First(&p).Error; e != nil {
				return e
			}
			if p.LastRun != s.JobID || c.Assets.Project != fmt.Sprintf("%s@%d", p.Code, p.Revision-1) {
				return core.Fail(409, "项目已在团队外更新，请核对后重新发起")
			}
			next := *c.Assets
			next.Project = p.key()
			c.Assets = &next
		}
	}
	return nil
}

func crewResourceGuide(db *gorm.DB, u core.Actor, d AgentRun) (string, error) {
	if d.BoardID == nil || d.PlanRole != "dispatch" && d.PlanRole != "staff" {
		return "", nil
	}
	var b board
	if e := db.Select("id,planning").Where("id=? AND owner_id=? AND kind='team'", *d.BoardID, u.ID).First(&b).Error; e != nil {
		return "", e
	}
	if b.Planning == nil || b.Planning.Crew == nil {
		return "", core.Conflict
	}
	c := b.Planning.Crew
	lab, web := c.skill("sandbox").Workspace, c.skill("browser").Workspace
	if lab == nil && web == nil {
		return "", nil
	}
	var x crewAssets
	if c.Assets != nil {
		x = *c.Assets
	}
	var notes []string
	if lab != nil {
		if x.Project != "" {
			notes = append(notes, "sandbox 以已授权项目根目录为当前目录，成功后的普通文件在下轮保留。仅用相对路径。")
		}
		if x.Packages != "" {
			notes = append(notes, "自动离线安装 "+x.Packages)
		}
		if x.Script != "" {
			notes = append(notes, "执行已授权技能脚本用 "+core.JSON(obj{"script": x.Script, "argv": []string{}, "stdin": ""})+"，勿再传 code 或 language。可按需传 argv 字符串数组或 stdin。")
		}
	}
	if web != nil {
		notes = append(notes, "browser 允许通过 steps 中的 {\"action\":\"open\",\"value\":\"https://目标网址\"} 跨站。")
		if x.Profile != "" {
			notes = append(notes, "起始站点必须支持会话。自动复用登录，支持的主机 "+strings.Join(web.SessionHosts, ", "))
		}
		if x.Upload != "" {
			notes = append(notes, "上传必须使用 "+core.JSON(obj{"action": "upload", "selector": "文件输入框CSS", "value": x.Upload, "destination": x.Destination})+"，需先打开表单所在页。")
		}
	}
	return "\n" + strings.Join(notes, " ") + " 项目、依赖与会话由服务绑定，不要传 project、packages、profile。未提及的资源不得调用。", nil
}
