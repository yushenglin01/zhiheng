package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

const plainTranscript = `state='succeeded' AND NOT hidden AND kind='chat' AND token_id IS NULL AND embed_id IS NULL AND flow_run_id IS NULL AND board_id IS NULL AND delegation='' AND thread_id IS NOT NULL AND file_count=0 AND memory_refs='' AND fact_count=0 AND quote_id IS NULL AND NOT EXISTS (SELECT 1 FROM ai_runs private_turn WHERE private_turn.thread_id=ai_runs.thread_id AND private_turn.id<ai_runs.id AND (private_turn.fact_count>0 OR private_turn.memory_refs<>'' OR private_turn.file_count>0))`

func (a *App) shareTranscript(r *request) (any, error) {
	var p struct {
		Allow bool `json:"allow"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if r.Token != nil {
		return nil, core.Denied
	}
	var until *time.Time
	err := r.manage(func(tx *gorm.DB) error {
		var d AgentRun
		q := tx.Where("id=? AND user_id=?", r.ID(), r.Actor.ID)
		if p.Allow {
			q = q.Where(plainTranscript).Where("user_revision=?", r.Actor.Revision)
		}
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d).Error; err != nil {
			return err
		}
		if p.Allow {
			if !agentAllowed(r.Actor, d.AgentID, "ai:agent:export") {
				return core.Denied
			}
			t, err := a.getThread(tx, r.Actor, *d.ThreadID, false)
			if err != nil || t.State != "open" {
				return core.Denied
			}
			if _, _, err = a.authorizeRun(tx, r.Actor, d); err != nil {
				return err
			}
			end := time.Now().Add(24 * time.Hour)
			until = &end
		}
		if err := tx.Model(&d).UpdateColumn("transcript_until", until).Error; err != nil {
			return err
		}
		return r.Audit(tx, "ai.transcript.consent", fmt.Sprintf("#%d · %t", d.ID, p.Allow))
	})
	return obj{"until": until}, err
}

const operationBase = `WITH period AS (SELECT ?::timestamptz AS lo,?::timestamptz AS hi),
 runs AS(SELECT id,user_id,agent_id,agent_name,model_name,skill_id,skill_name,kind,thread_id,state,created_at,ended_at,flow_run_id,review_by,reviewed_at FROM ai_runs,period WHERE created_at>=lo AND created_at<hi AND NOT hidden),
 metering AS(SELECT * FROM ai_usage,period WHERE created_at>=lo AND created_at<hi),
 usage_by_run AS (SELECT run_id, sum(input_tokens) AS inp,sum(output_tokens) AS outp FROM metering GROUP BY run_id) `

func operationTable(db *gorm.DB, lo, hi time.Time, name, head string, numbers []int, query string) (office.Table, error) {
	tab := office.Table{Name: name, Head: strings.Split(head, "|"), Numbers: numbers}
	rows, err := db.Raw(operationBase+query+" LIMIT 20001", lo, hi).Rows()
	if err != nil {
		return tab, err
	}
	defer rows.Close()
	vals := make([]sql.NullString, len(tab.Head))
	refs := make([]any, len(vals))
	for i := range vals {
		refs[i] = &vals[i]
	}
	for rows.Next() {
		if len(tab.Rows) == 20000 {
			return tab, core.Bad("单表超过两万行，请缩短报告期间")
		}
		if err := rows.Scan(refs...); err != nil {
			return tab, err
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			if v.Valid {
				row[i] = v.String
			}
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab, rows.Err()
}

func (a *App) consentedPairs(tx *gorm.DB, r *request, lo, hi time.Time) (map[int64][2]string, error) {
	var ids []int64
	if err := tx.Model(&AgentRun{}).Where(plainTranscript).Where("transcript_until>now() AND created_at>=? AND created_at<? AND EXISTS (SELECT 1 FROM ai_threads t WHERE t.id=ai_runs.thread_id AND t.state='open' AND t.owner_id=ai_runs.user_id AND t.owner_revision=ai_runs.user_revision)", lo, hi).Order("id").Limit(201).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) > 200 {
		return nil, core.Bad("获准会话超过 200 条，请缩短时间范围")
	}
	out := map[int64][2]string{}
	for _, id := range ids {
		var d AgentRun
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("transcript_until>clock_timestamp()").First(&d, id).Error; err != nil {
			return nil, err
		}
		owner, err := flowUser(tx, d.UserID, d.UserRevision)
		if err != nil || !agentAllowed(owner, d.AgentID, "ai:agent:export") || !agentAllowed(r.Actor, d.AgentID, "ai:runtime:transcript") {
			continue
		}
		if _, _, err = a.authorizeRun(tx, owner, d); err != nil {
			continue
		}
		var ans aiAnswer
		if json.Unmarshal([]byte(d.Output), &ans) != nil || ans.Text == "" {
			continue
		}
		out[id] = [2]string{d.Question, ans.Text}
	}
	return out, nil
}
func (a *App) exportOperations(r *request) (any, error) {
	var p struct {
		From       string `json:"from"`
		To         string `json:"to"`
		Transcript bool   `json:"transcript"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if !r.Actor.Admin() || r.Token != nil || r.Actor.Access.Limits.Agents != nil || p.Transcript && !r.Actor.Can("ai:runtime:transcript") {
		return nil, core.Denied
	}
	lo, e := time.ParseInLocation(time.DateOnly, p.From, config.Shanghai)
	end, err := time.ParseInLocation(time.DateOnly, p.To, config.Shanghai)
	if e != nil || err != nil || end.Before(lo) || end.After(startDay(time.Now())) || end.Sub(lo) >= 90*24*time.Hour {
		return nil, core.Bad("请选择最近已发生的日期，单次最多 90 天")
	}
	hi := end.AddDate(0, 0, 1)
	period := p.From + " 至 " + p.To
	if !a.limiter.Take("ops:"+r.Actor.Login, 8, time.Minute) {
		return nil, core.Fail(429, "报告生成过于频繁")
	}
	var data []byte
	err = r.DB.Transaction(func(tx *gorm.DB) error {
		var locked bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(716338118,?)", int32(a.spaceID)).Scan(&locked).Error; err != nil {
			return err
		}
		if !locked {
			return core.Conflict
		}
		var tabs []office.Table
		for _, q := range operationQueries {
			tab, err := operationTable(tx, lo, hi, q.name, q.head, q.numbers, q.query)
			if err != nil {
				return err
			}
			if tab.Name == "用户对话" && p.Transcript {
				pairs, err := a.consentedPairs(tx, r, lo, hi)
				if err != nil {
					return err
				}
				for _, row := range tab.Rows {
					id, _ := strconv.ParseInt(row[0], 10, 64)
					if pair, ok := pairs[id]; ok {
						row[6], row[7] = pair[0], pair[1]
					}
				}
			}
			tabs = append(tabs, tab)
		}
		var err error
		data, err = office.Workbook(period, tabs)
		if err != nil {
			return err
		}
		if err := store.Fresh(tx, r.Actor); err != nil {
			return err
		}
		return r.Audit(tx, "ai.runtime.operations", fmt.Sprintf("%s · 含获准正文 %t", period, p.Transcript))
	})
	if err != nil {
		return nil, err
	}
	r.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="zhiheng-operations-%s-%s.xlsx"`, p.From, p.To))
	r.Header("Cache-Control", "no-store")
	r.Data(200, office.ExcelType, data)
	return nil, nil
}

var operationQueries = []struct {
	name, head string
	numbers    []int
	query      string
}{
	{"概览汇总", "期间与维度|运行数|成功数|活跃用户|员工数|输入 Token|输出 Token", []int{1, 2, 3, 4, 5, 6}, `
 SELECT '本期合计',count(*),count(*) FILTER(WHERE state='succeeded'),count(DISTINCT user_id),count(DISTINCT agent_id),sum(inp),sum(outp) FROM runs r LEFT JOIN usage_by_run v ON v.run_id=r.id
 UNION ALL SELECT '上期合计',count(*),count(*) FILTER(WHERE state='succeeded'),count(DISTINCT user_id),count(DISTINCT agent_id),sum(v.inp),sum(v.outp)
 FROM ai_runs r CROSS JOIN period LEFT JOIN (SELECT run_id,sum(input_tokens) inp,sum(output_tokens) outp FROM ai_usage,period WHERE created_at>=lo-(hi-lo) AND created_at<lo GROUP BY run_id) v ON v.run_id=r.id WHERE NOT hidden AND created_at>=lo-(hi-lo) AND created_at<lo
 UNION ALL (SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'),count(*),count(*) FILTER(WHERE state='succeeded'),count(DISTINCT user_id),count(DISTINCT agent_id),sum(inp),sum(outp) FROM runs r LEFT JOIN usage_by_run v ON v.run_id=r.id GROUP BY 1 ORDER BY 1)
 UNION ALL (SELECT '员工 · '||agent_name,count(*),count(*) FILTER(WHERE state='succeeded'),count(DISTINCT user_id),1,sum(inp),sum(outp) FROM runs r LEFT JOIN usage_by_run v ON v.run_id=r.id GROUP BY agent_name ORDER BY 2 DESC,1 LIMIT 10)`},
	{"Token 用量", "日期|服务|模型|请求|输入|输出|未上报用量|平均每次已计量调用", []int{3, 4, 5, 6, 7}, `
 SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'),service,model,count(*),sum(input_tokens),sum(output_tokens),count(*) FILTER(WHERE input_tokens IS NULL OR output_tokens IS NULL),round(avg(input_tokens+output_tokens),2) FROM metering GROUP BY 1,2,3 ORDER BY 1,2,3`},
	{"技能统计", "技能编号|名称|类型|启用|绑定员工数|调用数|最近调用", []int{4, 5}, `
 SELECT s.id,s.name,s.kind,s.active,(SELECT count(*) FROM ai_agents a WHERE a.skill_id=s.id OR a.extra_skills @> jsonb_build_array(s.id)),count(r.id),to_char(max(r.created_at) AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') FROM ai_skills s LEFT JOIN runs r ON r.skill_id=s.id GROUP BY s.id ORDER BY 6 DESC,s.id`},
	{"用户统计", "用户编号|部门|用户|运行数|活跃天数|总时长秒|输入|输出|最近活跃", []int{3, 4, 5, 6, 7}, `
 SELECT u.id,u.dept,u.name,count(*),count(DISTINCT (r.created_at AT TIME ZONE 'Asia/Shanghai')::date),round(sum(extract(epoch FROM r.ended_at-r.created_at)),2),sum(inp),sum(outp),to_char(max(r.created_at) AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') FROM runs r JOIN users u ON r.user_id=u.id LEFT JOIN usage_by_run v ON v.run_id=r.id GROUP BY u.id ORDER BY 4 DESC,u.id`},
	{"用户对话", "运行号|用户编号|会话编号|员工|日期|状态|已授权提问|已授权回答", nil, `
 SELECT r.id,r.user_id,r.thread_id,r.agent_name,to_char(r.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),r.state,'','' FROM runs r JOIN ai_threads t ON t.id=r.thread_id AND t.state<>'trash' ORDER BY r.id DESC`},
	{"安全与审计", "时间|操作者编号|事件|结果|请求编号", nil, `
 SELECT to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),actor_id,action,outcome,request_id FROM events,period WHERE created_at>=lo AND created_at<hi ORDER BY id DESC`},
	{"渠道统计", "渠道别名|消息数|去重用户|交付数|失败或阻断|输入|输出", []int{1, 2, 3, 4, 5, 6}, `
 SELECT m.alias,count(*),count(DISTINCT l.owner_id),count(*) FILTER(WHERE m.state='delivered'),count(*) FILTER(WHERE m.state IN ('failed','blocked')),sum(inp),sum(outp) FROM im_messages m JOIN im_links l ON l.id=m.link_id CROSS JOIN period LEFT JOIN usage_by_run v ON v.run_id=m.run_id WHERE m.created_at>=lo AND m.created_at<hi GROUP BY 1 ORDER BY 1`},
	{"模型配置", "模型编号|配置名|服务别名|模型|启用|版本|参数|调用次数", []int{5, 7}, `
 SELECT m.id,m.name,m.provider,m.selected,m.active,m.revision,m.tune::text,(SELECT count(*) FROM runs r WHERE r.model_name=m.name) FROM ai_models m ORDER BY m.id`},
	{"定时任务", "类别|编号|执行编号|触发时间|状态|耗时秒|输入|输出", []int{5, 6, 7}, `
 SELECT '工作流',f.flow_id,f.id,to_char(f.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),f.state,round(extract(epoch FROM f.ended_at-f.created_at),2),sum(inp),sum(outp) FROM ai_flow_runs f CROSS JOIN period LEFT JOIN runs r ON r.flow_run_id=f.id LEFT JOIN usage_by_run v ON v.run_id=r.id WHERE f.created_at>=lo AND f.created_at<hi AND f.trigger_kind='schedule' GROUP BY f.id
 UNION ALL SELECT '报表投递',report_id,id,to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),status,round(extract(epoch FROM updated_at-created_at),2),NULL,NULL FROM deliveries,period WHERE created_at>=lo AND created_at<hi
 UNION ALL SELECT '触发器',trigger_id,id,to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),state,round(extract(epoch FROM ended_at-created_at),2),NULL,NULL FROM ai_events,period WHERE created_at>=lo AND created_at<hi ORDER BY 4 DESC`},
}
