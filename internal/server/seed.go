package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"time"

	"gorm.io/gorm"

	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/store"
)

// Seed is opt-in, transactional and restricted to databases initialized as demo.
func (a *App) Seed(ctx context.Context) error {
	if !a.Cfg.Demo {
		return nil
	}
	return a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338105)").Error; e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&store.Setting{}).Where("key='seed'").Count(&n).Error; e != nil || n != 0 {
			return e
		}
		var admin store.User
		if e := tx.First(&admin, "login='admin'").Error; e != nil {
			return e
		}
		hash, e := auth.Hash(config.Random(24))
		if e != nil {
			return e
		}
		users := []store.User{}
		for _, v := range [][]string{{"lin", "林知夏", "manager", "华东运营"}, {"chen", "陈嘉", "member", "华东运营"}, {"zhou", "周予安", "member", "华南运营"}} {
			u := store.User{Actor: core.Actor{Login: v[0], Name: v[1], Role: v[2], Dept: v[3], Active: true, Revision: 1}, Password: hash}
			if e = tx.Create(&u).Error; e != nil {
				return e
			}
			users = append(users, u)
		}
		in, spec := Sample(time.Now().In(config.Shanghai))
		snap, e := in.Read(ctx, a.Cfg.Services)
		if e != nil {
			return e
		}
		if e = spec.Validate(snap.Columns); e != nil {
			return e
		}
		src, e := createSource(tx, in, snap, admin.Actor)
		if e != nil {
			return e
		}
		src.Draft = core.JSON(spec)
		if _, e = enqueue(tx, &src, admin.Actor, src.Draft, src.SnapshotID, "publish"); e != nil {
			return e
		}
		for _, d := range []store.Document{
			{Title: "游戏投放指标口径", Body: "投放 ROI 等于所选周期充值收入与投放消耗之比。先汇总两个金额再相除，各渠道的 ROI 不能直接求平均。充值收入按支付成功日计入，金额单位为人民币元。", Level: "member", Dept: "*"},
			{Title: "日报复核清单", Body: "先检查数据更新时间和统计区间，确认是否已到昨日。按游戏和渠道下钻，核对异常波动。新增用户按归因日期计入。分部门报告按收件人的当前权限生成。", Level: "member", Dept: "*"},
			{Title: "渠道成本复盘流程", Body: "获客成本按投放消耗除以新增用户计算。复盘时分别检查素材、渠道和版本变化，保留数据版本及比较区间。", Level: "manager", Dept: "华东运营"},
		} {
			d.OwnerID = admin.ID
			d.Revision = 1
			if e = tx.Create(&d).Error; e != nil {
				return e
			}
		}
		t := store.Task{Title: "复核昨日渠道投放表现", OwnerID: admin.ID, AssigneeID: users[0].ID, Dept: users[0].Dept, Body: "核对投放消耗与充值收入，按渠道列出差异。请附统计范围和使用的指标版本。", Stage: "open", Revision: 1}
		if e = tx.Create(&t).Error; e != nil {
			return e
		}
		if e = tx.Create(&store.TaskEvent{TaskID: t.ID, Revision: 1, ActorID: admin.ID, Body: t.Body, Action: "create"}).Error; e != nil {
			return e
		}
		p := core.Plan{Source: src.ID, Group: "c2", Metrics: []string{"spend", "revenue", "roi", "installs"}}
		rep := store.Report{Name: "渠道投放日报", SourceID: src.ID, Plan: core.JSON(p), Days: 1, Recipients: core.JSON([]int64{admin.ID, users[0].ID}), OwnerID: admin.ID, Revision: 1, RunTime: "09:00", Frequency: "daily", WindowMode: "rolling"}
		if e = tx.Create(&rep).Error; e != nil {
			return e
		}
		if e = store.Audit(tx, admin.Actor, "demo.initialize", "示例工作区", "success", "seed"); e != nil {
			return e
		}
		return tx.Create(&store.Setting{Key: "seed", Value: "1"}).Error
	})
}
func Sample(now time.Time) (data.Input, core.Spec) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"日期", "部门", "渠道", "游戏", "投放消耗", "充值收入", "新增用户", "付费人数", "展示次数", "点击次数"})
	rng := rand.New(rand.NewPCG(17, 45))
	for d := 90; d >= 1; d-- {
		day := now.AddDate(0, 0, -d).Format(time.DateOnly)
		x := float64(90 - d)
		trend := 1 + x/152 + 0.11*math.Sin(x*.56) + .07*math.Cos(x*.37) + .05*math.Sin(x*1.7)
		for di, dept := range []string{"华东运营", "华南运营"} {
			for ci, ch := range []string{"巨量引擎", "腾讯广告", "快手磁力", "哔哩哔哩", "小红书"} {
				for gi, g := range []string{"星野纪元", "山海长歌", "云端远征"} {
					cost := float64(900-95*ci-71*gi-107*di) * trend * (.85 + rng.Float64()*.32)
					revenue := cost * (1.1 + .2*math.Sin(x*.71) - .065*float64(ci) + .054*float64(gi) + rng.Float64()*.51)
					installs := int(cost / (5.3 + float64(gi) + rng.Float64()*2))
					clicks := installs * (4 + rng.IntN(4))
					_ = w.Write([]string{day, dept, ch, g, fmt.Sprintf("%.2f", cost), fmt.Sprintf("%.2f", revenue), strconv.Itoa(installs), strconv.Itoa(int(float64(installs) * (.07 + .05*rng.Float64()))), strconv.Itoa(clicks * (18 + rng.IntN(11))), strconv.Itoa(clicks)})
				}
			}
		}
	}
	w.Flush()
	spec := core.Spec{Date: "c0", Dept: "c1", Dimensions: []core.Dimension{{Key: "c2", Name: "渠道", Level: "member"}, {Key: "c3", Name: "游戏", Level: "member"}, {Key: "c1", Name: "部门", Level: "admin"}}}
	for _, v := range [][]string{
		{"spend", "投放消耗", "sum", "c4", "", "元", "member", "各渠道实际投放金额"},
		{"revenue", "充值收入", "sum", "c5", "", "元", "member", "支付成功的充值金额"},
		{"roi", "投放 ROI", "ratio", "c5", "c4", "%", "member", "充值收入 ÷ 投放消耗 × 100%"},
		{"installs", "新增用户", "sum", "c6", "", "人", "member", "当日完成归因的新增用户"},
		{"paying", "付费人数", "sum", "c7", "", "人", "member", "按归因批次统计付费人数"},
		{"pay_rate", "付费率", "ratio", "c7", "c6", "%", "member", "付费人数 ÷ 新增用户 × 100%"},
		{"cpa", "获客成本", "ratio", "c4", "c6", "元", "manager", "投放消耗 ÷ 新增用户"},
		{"impressions", "展示次数", "sum", "c8", "", "次", "member", "广告曝光量"},
		{"clicks", "点击次数", "sum", "c9", "", "次", "member", "广告点击量"},
		{"ctr", "点击率", "ratio", "c9", "c8", "%", "member", "点击次数 ÷ 展示次数 × 100%"},
	} {
		spec.Metrics = append(spec.Metrics, core.Metric{Key: v[0], Name: v[1], Agg: v[2], Field: v[3], Denom: v[4], Unit: v[5], Level: v[6], Note: v[7]})
	}
	return data.Input{Name: "游戏投放明细", Kind: "csv", CSV: buf.String()}, spec
}
