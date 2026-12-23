package main

import "strings"

// Force a failed first review, then require the supervisor to use a different
// employee. A revision cannot pass without seeing both genuine prior jobs.
func crewFixture(user string) string {
	has := func(s string) bool { return strings.Contains(user, s) }
	switch {
	case has("请设计必要岗位"):
		if has("拒绝脚本") {
			return `{"name":"核算组","members":[{"name":"核算员","duty":"复算合成样本","ability":"sandbox"}]}`
		}
		if has("无权工具") {
			return `{"name":"测试团队","members":[{"name":"撰写员","duty":"成稿","ability":"chat"},{"name":"未授权员","duty":"查网页","ability":"browser"}]}`
		}
		return `{"name":"合成核对组","members":[{"name":"记录员","duty":"记录进度","ability":"chat"},{"name":"核对员","duty":"核对编号","ability":"chat"}]}`
	case has("还可派发"):
		switch {
		case has("拒绝脚本"):
			return `{"tasks":[{"member":1,"title":"实算","question":"核算合成值","arguments":{"language":"python","code":"print(12+13)"}}]}`
		case has("越界派工"):
			return `{"tasks":[{"member":1,"title":"第一项","question":"取样"},{"member":11,"title":"第二项","question":"越界"}]}`
		case has("补正编号为七"):
			return `{"finish":true}`
		case has("补查编号"):
			return `{"tasks":[{"member":2,"title":"补查","question":"查编号"}]}`
		case has("已收到原始样本"):
			return `{"finish":true}`
		default:
			return `{"tasks":[{"member":1,"title":"取样","question":"取样"}]}`
		}
	case has("职责 取样"):
		return "已收到原始样本"
	case has("职责 查编号") && has("补查编号") && has("已收到原始样本"):
		return "补正编号为七"
	case has("职责 汇总已核实的工作"):
		if has("补正编号为七") && has("补查编号") {
			return "# 合成联测报告\n\n## 核对结果\n完整成品七"
		}
		return "初稿缺编号"
	case has("职责 核验最新交付稿"):
		if has("完整成品七") && has("补正编号为七") {
			return `{"pass":true,"feedback":"已核实"}`
		}
		return `{"pass":false,"feedback":"补查编号"}`
	}
	return "没有收到指定前序结果"
}
