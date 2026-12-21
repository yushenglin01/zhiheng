#!/usr/bin/env python3
"""Independent decimal oracle for the synthetic 2,700-row demo fixture only."""

import base64
import csv
import datetime
import io
import json
import sys
from decimal import Decimal

from acceptance import MODE, TODAY, YDAY, approx, fixture, live, passed, plan, sql
from qa import ROOT, settings

if not __debug__ or settings(MODE)["ZH_MODE"] != "demo":
    raise SystemExit("Isolated synthetic QA environment required")

admin, lin, chen, zhou = fixture()
s = live(admin)
sid = s["id"]
assert s["rowCount"] == 2700 and s["to"] == YDAY, "Use a QA instance seeded today"
assert not admin.call("/info")["model"]
raw = sql(
    MODE,
    f"SELECT encode(payload,'base64') FROM snapshots WHERE id=(SELECT snapshot_id FROM sources WHERE id={sid});",
    "zhiheng",
)
rows = list(csv.reader(io.StringIO(base64.b64decode(raw).decode())))[1:]
assert len(rows) == 2700 and {r[1] for r in rows} == {"华东运营", "华南运营"}
idx = {"day": 0, "c1": 1, "c2": 2, "c3": 3}
fields = {"spend": 4, "revenue": 5, "installs": 6, "paying": 7, "impressions": 8, "clicks": 9}
ratio = {"roi": (5, 4, 100), "pay_rate": (7, 6, 100), "ctr": (9, 8, 100), "cpa": (4, 6, 1)}
units = {
    "spend": "元",
    "revenue": "元",
    "installs": "人",
    "paying": "人",
    "impressions": "次",
    "clicks": "次",
    "roi": "%",
    "pay_rate": "%",
    "ctr": "%",
    "cpa": "元",
}


def oracle(records, key):
    def total(i):
        return sum((Decimal(r[i]) for r in records), Decimal(0))

    if key in fields:
        return total(fields[key])
    n, d, k = ratio[key]
    return total(n) * k / total(d)


def day(i):
    return (TODAY - datetime.timedelta(days=i)).isoformat()


def case(user, text, keys, n=7, group="", cond="", value="", end=1, dates=None):
    start, stop = dates or (day(end + n - 1), day(end))
    return user, text, {**plan(sid, keys.split(), group, start, stop), "filterBy": cond, "filterValue": value}


week = (day(TODAY.isoweekday() + 6), day(TODAY.isoweekday()))
prev = TODAY.replace(day=1) - datetime.timedelta(days=1)
month = (prev.replace(day=1).isoformat(), prev.isoformat())
cases = [
    case(chen, "昨天投放消耗是多少？", "spend", 1),
    case(zhou, "昨日的充值收入", "revenue", 1),
    case(lin, "前天获客成本", "cpa", 1, end=2),
    case(admin, "按部门统计近7天的充值收入和投放消耗", "spend revenue", group="c1"),
    case(chen, "帮我看看近七天投放 ROI 趋势", "roi", group="day"),
    case(zhou, "过去3天各渠道新增用户", "installs", 3, "c2"),
    case(admin, "最近14天按游戏汇总付费人数", "paying", 14, "c3"),
    case(lin, "近三十天的点击率", "ctr", 30),
    case(chen, "近一周的展示次数和点击次数", "impressions clicks"),
    case(zhou, "近两周充值收入走势", "revenue", 14, "day"),
    case(lin, "上周按渠道统计获客成本", "cpa", group="c2", dates=week),
    case(admin, "上月投放 ROI 和付费率", "roi pay_rate", dates=month),
    case(chen, "近7天的巨量引擎投放消耗", "spend", cond="c2", value="巨量引擎"),
    case(zhou, "渠道=小红书 近3天各游戏付费人数", "paying", 3, "c3", "c2", "小红书"),
    case(lin, "游戏=星野纪元 昨天各渠道充值收入", "revenue", 1, "c2", "c3", "星野纪元"),
    case(admin, "部门=华东运营 近14天的展示次数", "impressions", 14, "", "c1", "华东运营"),
    case(chen, "请问云端远征的点击率是多少", "ctr", cond="c3", value="云端远征"),
    case(zhou, "近一个月按游戏统计付费率", "pay_rate", 30, "c3"),
    case(lin, "最近一个月按日展示获客成本", "cpa", 30, "day"),
    case(admin, "最近90天各部门的点击次数", "clicks", 90, "c1"),
    case(chen, "渠道=腾讯广告 近7天每日新增用户", "installs", 7, "day", "c2", "腾讯广告"),
    case(zhou, "昨日快手磁力的投放 ROI", "roi", 1, "", "c2", "快手磁力"),
    case(lin, "近十四天充值收入、投放消耗、获客成本", "spend revenue cpa", 14),
    case(admin, "近七天按渠道分组展示次数和点击率", "impressions ctr", 7, "c2"),
    case(chen, f"{day(8)}至{day(3)}投放消耗按日分组", "spend", 6, "day", end=3),
    case(zhou, f"{day(9)}新增用户", "installs", 1, end=9),
    case(lin, "游戏：山海长歌 上个月投放消耗", "spend", cond="c3", value="山海长歌", dates=month),
    case(
        admin, "部门=华南运营 上周各渠道的点击率", "ctr", group="c2", cond="c1", value="华南运营", dates=week
    ),
    case(chen, "昨天的哔哩哔哩充值收入", "revenue", 1, "", "c2", "哔哩哔哩"),
    case(zhou, "近90天每日投放消耗和投放 ROI", "spend roi", 90, "day"),
]


def verify(user, text, expected):
    answer = user.call("/ask", {"question": text, "sourceId": sid})
    result = answer["result"]
    assert result["plan"] == expected, (result["plan"], expected)
    assert result["version"] == s["currentId"] and not result["limited"]
    scope = "全部部门" if user == admin else user.user["department"]
    assert result["scope"] == scope and scope in answer["message"]["answer"]
    assert {m["key"]: m["unit"] for m in result["metrics"]} == {k: units[k] for k in expected["metrics"]}
    selected = [
        r
        for r in rows
        if expected["from"] <= r[0] <= expected["to"]
        and (user == admin or r[1] == scope)
        and (not expected["filterBy"] or r[idx[expected["filterBy"]]] == expected["filterValue"])
    ]
    assert selected
    for k in expected["metrics"]:
        approx(result["total"][k], oracle(selected, k))
    group = expected["group"]
    if group:
        grouped = {}
        for row in selected:
            grouped.setdefault(row[idx[group]], []).append(row)
        assert len(result["rows"]) == len(grouped) and {r[group] for r in result["rows"]} == set(grouped)
        for r in result["rows"]:
            for k in expected["metrics"]:
                approx(r[k], oracle(grouped[r[group]], k))
    direct = user.call("/query", expected)
    assert result["rows"] == direct["rows"] and result["total"] == direct["total"]
    return answer["conversation"]["id"]


errors = []
for i, (user, text, expected) in enumerate(cases, 1):
    try:
        verify(user, text, expected)
    except AssertionError as e:
        print("Mismatch", i, text, str(e)[:240], flush=True)
        errors.append(i)
if errors:
    sys.exit(f"{len(errors)} of {len(cases)} cases failed")
passed(
    "合成问数逐题核对日期、角色、筛选、分组、单位、整体值和逐行数值",
    questions=len(cases),
    oracle="CSV + Decimal",
)
uncertain = [
    "昨天消耗为什么上涨",
    "近7天充值收入同比增长率",
    "查询未知指标",
    "上周和上个月的投放消耗",
    "按渠道和游戏统计充值收入",
    "近7天未知平台的投放消耗",
    "渠道=小红书 游戏=星野纪元 投放消耗",
    "预测明天的投放消耗",
]
for q in uncertain:
    e = lin.call("/ask", {"sourceId": sid, "question": q}, want=400)
    assert "result" not in e
passed("不支持、歧义或未知条件返回澄清", questions=len(uncertain))

q = plan(sid, ["spend"], "c2")
tid = admin.call("/ask", {"sourceId": sid, "question": "昨天投放消耗"})["conversation"]["id"]
negative = [
    ("/sources/" + str(sid), None, 403),
    ("/releases/" + str(s["currentId"]), None, 403),
    ("/events", None, 403),
    ("/connections", None, 403),
    ("/connections", {}, 403),
    ("/sources/preview", {}, 403),
    ("/sources", {}, 403),
    ("/users", {}, 403),
    ("/documents", {}, 403),
    ("/chats/" + str(tid), None, 404),
    ("/ask", {"conversationId": tid, "sourceId": sid, "question": "昨天投放消耗"}, 404),
    ("/ask", {"sourceId": sid, "question": "全公司投放消耗"}, 403),
    ("/ask", {"sourceId": sid, "question": "所有部门的充值收入"}, 403),
    ("/ask", {"sourceId": sid, "question": "查询华南运营的投放消耗"}, 400),
    ("/ask", {"sourceId": sid, "question": "获客成本"}, 400),
    ("/query", {**q, "metrics": ["cpa"]}, 403),
    ("/query", {**q, "group": "c1"}, 403),
    ("/query", {**q, "filterBy": "c1", "filterValue": "华南运营"}, 403),
    ("/query", {**q, "export": True}, 403),
    ("/pivot", {**q, "across": "c1", "version": s["currentId"]}, 403),
    ("/pivot", {**q, "across": "c3", "version": s["currentId"], "export": True}, 403),
    ("/query", {**q, "department": "华南运营"}, 400),
    ("/query", {**q, "sql": "unsupported"}, 400),
    (
        "/reports",
        {"name": "不可分发", "query": q, "days": 1, "runTime": "09:00", "targets": [zhou.user["id"]]},
        400,
    ),
]
for path, data, want in negative:
    e = chen.call(path, data, want=want)
    assert set(e) == {"requestId", "error"}
passed("权限与无效请求拒绝且没有返回数据", requests=len(negative))
(ROOT / ".local/questions.json").write_text(
    json.dumps(
        [{"actor": u.user["login"], "question": t, "expected": p} for u, t, p in cases],
        ensure_ascii=False,
        indent=2,
    )
)
