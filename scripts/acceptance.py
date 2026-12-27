#!/usr/bin/env python3
"""Black-box acceptance for the isolated fixture built by qa.py.

All data is synthetic. No external hosts, no 3rd-party Python modules.
"""

import concurrent.futures
import copy
import csv
import datetime
import http.client
import io
import json
import math
import os
import secrets
import sys
import time

from qa import INSTANCES, dc, directory, settings, sql, wait_ready

if not __debug__:
    raise SystemExit("Run with assertions enabled")
MODE = "amd64" if os.getenv("ZH_QA_ARCH") == "amd64" else "demo"
STAMP = secrets.token_hex(4)
TZ = datetime.timezone(datetime.timedelta(hours=8))
TODAY = datetime.datetime.now(TZ).date()
YDAY = (TODAY - datetime.timedelta(days=1)).isoformat()


def passed(label, **facts):
    print("PASS", label, json.dumps(facts, ensure_ascii=False) if facts else "", flush=True)


def wait(fn, limit=50, interval=0.65):
    end = time.monotonic() + limit
    while time.monotonic() < end:
        result = fn()
        if result:
            return result
        time.sleep(interval)
    raise AssertionError("Timeout: " + repr(fn))


def approx(a, b):
    assert math.isclose(float(a), float(b), rel_tol=1e-9, abs_tol=1e-5), (a, b)


class Client:
    transport = staticmethod(http.client.HTTPConnection)

    def __init__(self, mode=MODE):
        self.mode = mode
        self.port = INSTANCES[mode][0]
        self.url = "http://127.0.0.1:" + str(self.port)
        assert settings(mode)["ZH_PUBLIC_URL"] == self.url
        self.cookie = self.csrf = ""
        self.user = {}

    def call(self, path, payload=None, method=None, want=200, headers=None, raw=False):
        h = self.transport("127.0.0.1", self.port, timeout=80)
        head = {
            "Content-Type": "application/json",
            "Origin": self.url,
            "Cookie": self.cookie,
            "X-CSRF-Token": self.csrf,
        }
        head.update(headers or {})
        h.request(
            method or ("GET" if payload is None else "POST"),
            "/api" + getattr(self,"api_prefix","") + path,
            None if payload is None else json.dumps(payload, ensure_ascii=False).encode(),
            head,
        )
        resp = h.getresponse()
        self.last_status = resp.status
        self.server_timing = resp.getheader('Server-Timing', '')
        body = resp.read()
        h.close()
        if hasattr(h, "finish"):
            h.finish()
        if isinstance(want, int):
            want = (want,)
        if resp.status not in want:
            msg = "unexpected response"
            try:
                msg = json.loads(body).get("error", msg)
            except Exception:
                pass
            raise AssertionError(
                f"{path} expected {want}, received {resp.status} {msg} request={resp.getheader('X-Request-Id')}"
            )
        assert "no-store" in resp.getheader("Cache-Control", "")
        assert resp.getheader("X-Request-Id")
        cookie = resp.getheader("Set-Cookie")
        if cookie:
            assert "HttpOnly" in cookie and "SameSite=Strict" in cookie
            self.cookie = cookie.split(";")[0]
        if raw:
            return body
        data = json.loads(body)
        if resp.status >= 400:
            assert data.get("requestId") and "error" in data
        if isinstance(data, dict) and "csrf" in data:
            self.csrf = data["csrf"]
            self.user = data["user"]
        return data

    def login(self, name="admin", password=None):
        self.call("/login", {"login": name, "demo": password is None, "password": password or ""})
        return self


def live(client):
    sources = client.call("/sources")["items"]
    assert sources
    return next((s for s in sources if s["name"] == "游戏投放明细" and s["currentId"]), None)


def metric(key, name, field, level="member", agg="sum", denom="", unit="元"):
    return {
        "key": key,
        "name": name,
        "agg": agg,
        "field": field,
        "denominator": denom,
        "unit": unit,
        "level": level,
        "note": "",
    }


def spec():
    return {
        "dateField": "c0",
        "deptField": "c1",
        "dimensions": [
            {"key": "c2", "name": "城市", "level": "member"},
            {"key": "c1", "name": "部门", "level": "admin"},
        ],
        "metrics": [
            metric("sales", "销售额", "c3"),
            metric("orders", "订单量", "c4", unit="单"),
            metric("average", "客单价", "c3", "manager", "ratio", "c4"),
            metric("records", "记录数", "", "admin", "count", unit="行"),
            metric("places", "城市数", "c2", "admin", "distinct", unit="座"),
        ],
    }


def plan(source, metrics=None, group="", start=YDAY, end=YDAY):
    return {
        "sourceId": source,
        "metrics": metrics or ["sales"],
        "from": start,
        "to": end,
        "group": group,
        "filterBy": "",
        "filterValue": "",
    }


def release(c, queued, expected="ready"):
    def terminal():
        r = c.call("/releases/" + str(queued["id"]))
        return r if r["phase"] in ("failed", "ready") else None

    out = wait(terminal, 115)
    assert out["phase"] == expected, (out["id"], out["phase"], out["detail"])
    return out


def fixture():
    guest = Client()
    assert guest.call("/info")["demo"] is True
    guest.call("/sources", want=401)
    admin, lin, chen, zhou = [Client().login(v) for v in ("admin", "lin", "chen", "zhou")]
    wait(lambda: live(admin))
    return admin, lin, chen, zhou


def dashboard(admin, lin, chen, zhou):
    s = live(admin)
    assert s["rowCount"] == 2700
    q = plan(s["id"], ["spend", "revenue", "roi"], "day", s["from"], s["to"])
    values = [u.call("/query", q) for u in (admin, lin, chen, zhou)]
    all_rows, east, east_member, south = values
    assert all(len(v["rows"]) == 90 for v in values)
    for a, b, c, d in zip(*(v["rows"] for v in values)):
        assert a["day"] == b["day"] == c["day"] == d["day"]
        approx(a["spend"], c["spend"] + d["spend"])
        approx(b["spend"], c["spend"])
    for v in values:
        approx(v["total"]["roi"], v["total"]["revenue"] * 100 / v["total"]["spend"])
    assert east["scope"] == east_member["scope"] == "华东运营" and south["scope"] == "华南运营"
    assert not chen.call("/sources")["aliases"]
    assert not any(m["key"] == "cpa" for m in live(chen)["spec"]["metrics"])
    for endpoint in ("/events", "/sources/" + str(s["id"]), "/releases/" + str(s["currentId"])):
        chen.call(endpoint, want=403)
    for change in (
        {"metrics": ["cpa"]},
        {"group": "c1"},
        {"filterBy": "c1", "filterValue": "华南运营"},
        {"export": True},
    ):
        chen.call("/query", {**q, **change}, want=403)
    chen.call("/query", {**q, "sql": "not-a-query"}, want=400)
    chen.call("/query", q, want=403, headers={"X-CSRF-Token": ""})
    chen.call("/query", q, want=403, headers={"Origin": "https://untrusted.invalid"})
    chen.call("/query", q, want=415, headers={"Content-Type": "text/plain"})
    admin.call("/query", {**q, "version": s["currentId"] + 100000}, want=409)
    resp = chen.call("/ask", {"question": f"{YDAY}投放消耗和充值收入按渠道汇总", "sourceId": s["id"]})
    assert resp["result"]["plan"]["group"] == "c2"
    implicit = chen.call("/ask", {"question": f"{YDAY}巨量引擎的投放消耗", "sourceId": s["id"]})["result"]
    exact = chen.call("/query", {**plan(s["id"], ["spend"]), "filterBy": "c2", "filterValue": "巨量引擎"})
    assert implicit["plan"]["filterBy"] == "c2" and implicit["total"] == exact["total"]
    chen.call("/ask", {"question": f"{YDAY}其他未知平台的投放消耗", "sourceId": s["id"]}, want=400)
    tid = resp["conversation"]["id"]
    follow = chen.call("/ask", {"conversationId": tid, "question": "按游戏呢", "sourceId": s["id"]})
    assert follow["result"]["plan"]["group"] == "c3" and follow["result"]["plan"]["metrics"] == [
        "spend",
        "revenue",
    ]
    assert len(chen.call(f"/chats/{tid}")) == 2
    zhou.call(f"/chats/{tid}", want=404)
    chen.call("/ask", {"question": "全公司投放消耗", "sourceId": s["id"]}, want=403)
    chen.call(f"/chats/{tid}", {}, "DELETE")
    chen.call(f"/chats/{tid}", want=404)
    pivot = {**q, "metrics": ["roi"], "group": "c2", "across": "c3", "version": s["currentId"]}
    matrix = chen.call("/pivot", pivot)
    assert len(matrix["rows"]) == 5 and len(matrix["columns"]) == 3
    approx(matrix["total"], east_member["total"]["roi"])
    expected = chen.call("/query", {**q, "group": "c2"})
    groups = {r["c2"]: r["roi"] for r in expected["rows"]}
    for i, name in enumerate(matrix["rows"]):
        approx(matrix["rowTotals"][i], groups[name])
    chen.call("/pivot", {**pivot, "across": "c1"}, want=403)
    chen.call("/pivot", {**pivot, "export": True}, want=403)
    assert "整体" in lin.call("/pivot", {**pivot, "export": True}, raw=True).decode()
    passed("透视表非加性指标、交叉维度权限和导出", rows=5, columns=3)
    passed(
        "Rill 90 天逐行权限、汇总比率、会话追问、跨部门拒绝、CSRF",
        all=all_rows["total"]["spend"],
        east=east["total"]["spend"],
        south=south["total"]["spend"],
    )


def connections(admin, lin, chen, zhou):
    credentials = (directory(MODE) / "secrets/.qa-key").read_text().strip()
    for other in [lin, chen, zhou]:
        other.call("/connections", want=403)
        other.call("/connections", {}, want=403)
        assert not other.call("/sources")["aliases"]
    cfg = {
        "name": "平台只读连接-" + STAMP,
        "login": "qa_reader",
        "password": credentials,
        "target": "fixture",
    }
    listing = admin.call("/connections")
    assert listing["targets"]["fixture"]["database"] == "postgres"
    admin.call("/connections", {**cfg, "target": "unknown"}, want=400)
    admin.call("/connections", {**cfg, "host": "external.example"}, want=400)
    saved = admin.call("/connections", cfg)
    path = "/connections/" + str(saved["id"])
    assert saved["active"] and saved["alias"].startswith("@")
    listing = json.dumps([saved, admin.call("/connections"), admin.call("/events")])
    assert all(v not in listing for v in ("postgres://", 'password":', 'secret":', credentials))
    assert credentials.encode().hex() not in sql(
        MODE, f"SELECT encode(secret,'hex') FROM pg_connections WHERE id={saved['id']};", "zhiheng"
    )
    test = {
        "name": "查验已登记连接",
        "kind": "postgres",
        "alias": saved["alias"],
        "schema": "biz",
        "table": "daily",
    }
    assert admin.call("/sources/preview", test)["rows"] == 60
    admin.call(path, {"revision": 1, "active": True, "password": credentials}, "PUT")
    admin.call(path, {"revision": 1, "active": False}, "PUT", 409)
    admin.call(path, {"revision": 2, "active": False}, "PUT")
    admin.call("/sources/preview", test, want=400)
    assert saved["alias"] not in [x["key"] for x in admin.call("/sources")["aliases"]]
    admin.call(path, {"revision": 3, "active": True}, "PUT")
    assert admin.call("/sources/preview", test)["rows"] == 60
    admin.call(path, {"revision": 4, "active": False}, "PUT")
    passed("平台登记 PostgreSQL、密文持久化、轮换、停用恢复与非管理员拒绝")


def postgres(admin, lin, chen, zhou):
    assert "orders" in [a["key"] for a in admin.call("/sources")["aliases"]]
    sql(MODE, "UPDATE biz.adjustments SET amount=0 WHERE id=1;")
    cfg = {
        "kind": "postgres",
        "name": "只读订单-" + STAMP,
        "alias": "orders",
        "schema": "biz",
        "table": "daily",
        "fields": ["day", "dept", "city", "sales", "orders"],
    }
    for bad in ({"table": "adjustments", "fields": []}, {"schema": "pg_catalog"}, {"alias": "unregistered"}):
        admin.call("/sources/preview", {**cfg, **bad}, want=400)
    preview = admin.call("/sources/preview", cfg)
    assert preview["rows"] == 60 and len(preview["sample"]) == 5
    src = admin.call("/sources", cfg)
    sid = src["id"]
    path = "/sources/" + str(sid)
    assert "dsn" not in json.dumps(admin.call(path)) and "qa_reader" not in json.dumps(admin.call(path))
    model = spec()
    put = {"revision": src["revision"], "spec": model}
    saved = admin.call(path + "/draft", put, "PUT")
    admin.call(path + "/publish", put, want=409)
    queued = admin.call(path + "/publish", {**put, "revision": saved["revision"]})
    first = release(admin, queued)
    q = plan(sid, ["sales", "orders", "average", "records", "places"])
    initial = admin.call("/query", q)
    approx(initial["total"]["sales"], 302)
    approx(initial["total"]["average"], 302 / 30)
    assert initial["total"]["records"] == 2 and initial["total"]["places"] == 2
    approx(lin.call("/query", plan(sid, ["average"]))["total"]["average"], 10.1)
    approx(chen.call("/query", plan(sid))["total"]["sales"], 101)
    approx(zhou.call("/query", plan(sid))["total"]["sales"], 201)
    chen.call("/query", plan(sid, ["average"]), want=403)
    none = chen.call("/query", {**plan(sid, ["sales"], "c2"), "filterBy": "c2", "filterValue": "深圳"})
    assert none["rows"] == [] and none["total"]["sales"] is None
    passed("PostgreSQL 只读视图接入、语义发布、空结果和行级隔离", source=sid, release=first["id"], sales=302)

    def revision():
        return admin.call(path)["source"]["revision"]

    sql(MODE, "UPDATE biz.adjustments SET amount=25 WHERE id=1;")
    cur = revision()
    with concurrent.futures.ThreadPoolExecutor(2) as exe:
        attempts = list(
            exe.map(lambda _: admin.call(path + "/refresh", {"revision": cur}, want=(200, 409)), range(2))
        )
    assert sum("id" in r for r in attempts) == 1
    second = release(admin, next(r for r in attempts if "id" in r))
    approx(chen.call("/query", plan(sid))["total"]["sales"], 126)
    admin.call("/query", {**q, "version": first["id"]}, want=409)
    restricted = copy.deepcopy(model)
    restricted["metrics"][0]["level"] = "admin"
    release(admin, admin.call(path + "/publish", {"revision": revision(), "spec": restricted}))
    chen.call("/query", plan(sid), want=403)
    previous = release(
        admin, admin.call(path + "/rollback", {"revision": revision(), "releaseId": first["id"]})
    )
    chen.call("/query", plan(sid), want=403)
    approx(admin.call("/query", q)["total"]["sales"], 327)
    before_schedule = release(admin, admin.call(path + "/publish", {"revision": revision(), "spec": model}))
    admin.call(path + "/schedule", {"revision": revision(), "minutes": 14}, "PUT", 400)
    admin.call(path + "/schedule", {"revision": revision(), "minutes": 15}, "PUT")
    assert admin.call(path)["source"]["refreshMinutes"] == 15
    sql(MODE, "UPDATE biz.adjustments SET amount=30 WHERE id=1;")
    # Advance only the fixture clock for this job. The real worker must do the import and publish it.
    sql(MODE, f"UPDATE sources SET refresh_due=now()-interval '1 second' WHERE id={int(sid)};", "zhiheng")
    # Do not race a query against publication. A request crossing the switch
    # must fail with 409 and must not leak a result from the previous release.
    def active_version():
        current = admin.call(path)["source"]["currentId"]
        return current if current and current != before_schedule["id"] else None

    scheduled = wait(active_version, 55, 1.2)
    result = admin.call("/query", {**plan(sid), "version": scheduled})
    assert result["version"] == scheduled and result["total"]["sales"] == 332
    admin.call("/query", {**plan(sid), "version": before_schedule["id"]}, want=409)
    admin.call(path + "/schedule", {"revision": revision(), "minutes": 0}, "PUT")
    passed(
        "并发刷新只接受一次、旧版本拒绝、回退保留收紧权限、定期刷新",
        refresh=second["id"],
        rollback=previous["id"],
        newSales=332,
    )
    return sid


def csv_source(admin, lin, chen, zhou):
    rows = f"日期,部门,城市,销售额,订单量\n{YDAY},华东运营,=unsafe,100,10\n{YDAY},华南运营,002,200,0\n"
    cfg = {"kind": "csv", "csv": rows, "name": "CSV-" + STAMP}
    for invalid in ("a,b\n1,2", "date,a,a\n2025-01-01,a,b", "date,dept\n2025-01-01"):
        admin.call("/sources/preview", {**cfg, "csv": invalid}, want=400)
    s = admin.call("/sources", cfg)
    sid = s["id"]
    path = "/sources/" + str(sid)
    v = release(admin, admin.call(path + "/publish", {"revision": s["revision"], "spec": spec()}))
    out = admin.call("/query", plan(sid, ["sales", "average"], "c2"))
    assert out["rows"][0]["c2"] == "002" and out["rows"][0]["average"] is None
    export = lin.call("/query", {**plan(sid, ["sales"], "c2"), "export": True}, raw=True)
    data = list(csv.reader(io.StringIO(export.decode("utf-8-sig"))))
    assert data[1][0] == "'=unsafe" and len(data) == 2
    bad = {"revision": admin.call(path)["source"]["revision"], "csv": rows.replace("华东运营", "")}
    release(admin, admin.call(path + "/refresh", bad), "failed")
    assert admin.call(path)["source"]["currentId"] == v["id"]
    approx(chen.call("/query", plan(sid))["total"]["sales"], 100)
    admin.call(
        path + "/refresh",
        {"revision": admin.call(path)["source"]["revision"], "csv": rows.replace("城市", "区域")},
        want=400,
    )
    assert len(zhou.call("/query", plan(sid, ["sales"], "c2"))["rows"]) == 1
    passed("CSV 校验、前导零、分母为零、导出安全和发布失败保留旧版本", release=v["id"])
    return sid


def audiences(admin, lin, chen, zhou):
    data = f"日期,部门,城市,销售额,订单量\n{YDAY},华东运营,杭州,120,5\n{YDAY},华南运营,深圳,150,6\n"
    item = admin.call("/sources", {"kind": "csv", "csv": data, "name": "部门可见范围-" + STAMP})
    sid = item["id"]
    base = "/sources/" + str(sid)
    rev = lambda: admin.call(base)["source"]["revision"]

    def publish(model):
        return release(admin, admin.call(base + "/publish", {"revision": rev(), "spec": model}))

    model = spec()
    approved = publish(model)
    q = plan(sid)
    conv = zhou.call("/ask", {"question": "昨天销售额", "sourceId": sid})["conversation"]["id"]
    saved = zhou.call(
        "/cards",
        {"version": approved["id"], "query": q, "title": "原查询条件", "layout": "totals", "rolling": True},
    )
    zhou.call(
        "/reports",
        {"query": q, "name": "原查询报表", "targets": [zhou.user["id"]], "days": 1, "runTime": "10:00"},
    )
    protected = {**model, "audience": "selected", "departments": ["华东运营"]}
    admin.call(base + "/publish", {"revision": rev(), "spec": {**protected, "departments": []}}, want=400)
    publish(protected)
    assert not [v for v in zhou.call("/sources")["items"] if v["id"] == sid]
    assert not zhou.call(f"/chats?sourceId={sid}")
    assert not [v for v in zhou.call("/reports") if v["sourceId"] == sid]
    zhou.call("/chats/" + str(conv), want=403)
    zhou.call("/query", q, want=403)
    zhou.call("/ask", {"question": "昨天销售额", "sourceId": sid}, want=403)
    c = next(v for v in zhou.call("/cards") if v["id"] == saved["id"])
    assert "query" not in c and c["title"] != "原查询条件"
    zhou.call("/cards/" + str(c["id"]), {}, "DELETE")
    approx(chen.call("/query", q)["total"]["sales"], 120)
    approx(admin.call("/query", q)["total"]["sales"], 270)
    release(admin, admin.call(base + "/rollback", {"revision": rev(), "releaseId": approved["id"]}))
    zhou.call("/query", q, want=403)
    publish({**model, "audience": "admin"})
    chen.call("/query", q, want=403)
    approx(admin.call("/query", q)["total"]["sales"], 270)
    passed("数据源授权收紧，目录、查询、看板、会话、计划及回退路径逐项检查")


def cards(admin, lin, chen, zhou):
    item = live(chen)
    p = {
        "title": "我的趋势-" + STAMP,
        "layout": "chart",
        "query": plan(item["id"], ["spend"], "day", item["from"], item["to"]),
        "version": item["currentId"],
        "rolling": True,
    }
    chen.call("/cards", {**p, "version": 9999999}, want=409)
    chen.call("/cards", {**p, "query": plan(item["id"], ["cpa"], "day")}, want=403)
    card = chen.call("/cards", p)
    path = "/cards/" + str(card["id"])
    for user in (zhou, lin, admin):
        assert not [v for v in user.call("/cards") if v["id"] == card["id"]]
        user.call(path, {}, "DELETE", 404)
    chen.call(path + "/top", {})
    v = chen.call("/cards")[0]
    assert v["days"] == 90 and v["query"] == p["query"] and "result" not in v
    assert chen.call("/query", {**v["query"], "version": v["version"]})["scope"] == "华东运营"
    chen.call(path, {}, "DELETE")
    assert not [v for v in chen.call("/cards") if v["id"] == card["id"]]
    passed("个人看板按当前权限重算、版本校验、跨账户读写拒绝和移除")


def calendar(admin, lin, chen, zhou):
    s = live(admin)
    template = {
        "name": "周期测试-" + STAMP,
        "query": plan(s["id"], ["spend"], "day"),
        "targets": [admin.user["id"]],
        "scheduled": True,
        "runTime": "00:00",
        "days": 1,
        "frequency": "weekly",
        "windowMode": "previous_week",
        "runDay": TODAY.isoweekday(),
    }
    admin.call("/reports", {**template, "runDay": 8}, want=400)
    week_end = TODAY - datetime.timedelta(days=TODAY.isoweekday())
    month_end = TODAY.replace(day=1) - datetime.timedelta(days=1)
    cases = [
        (template, week_end - datetime.timedelta(days=6), week_end),
        (
            {
                **template,
                "name": "月报-" + STAMP,
                "frequency": "monthly",
                "runDay": TODAY.day,
                "windowMode": "previous_month",
            },
            month_end.replace(day=1),
            month_end,
        ),
        ({**template, "name": "其他日期-" + STAMP, "runDay": TODAY.isoweekday() % 7 + 1}, None, None),
    ]
    saved = [admin.call("/reports", p[0]) for p in cases]

    def done():
        reports = {v["reportId"]: v for v in admin.call("/deliveries") if v["status"] == "done"}
        if all(rep["id"] in reports for rep in saved[:2]):
            return reports

    reports = wait(done, 55, 1)
    for (p, start, end), rep in zip(cases, saved):
        assert (rep["id"] in reports) == bool(start)
        if start:
            result = admin.call("/deliveries/" + str(reports[rep["id"]]["id"]))
            assert result["plan"]["from"] == start.isoformat() and result["plan"]["to"] == end.isoformat()
            assert len(result["rows"]) == (end - start).days + 1
            assert admin.call(f"/reports/{rep['id']}/run", {})["added"] == 0
        admin.call(f"/reports/{rep['id']}", {**p, "scheduled": False, "revision": rep["revision"]}, "PUT")
    passed(
        "周报和月报自然周期、非执行日跳过、当天重复运行去重",
        weekEnd=week_end.isoformat(),
        monthEnd=month_end.isoformat(),
    )


def reports(admin, lin, chen, zhou):
    s = live(admin)
    query = plan(s["id"], ["spend", "revenue", "roi"], "c2")
    payload = {
        "name": "分部门投放日报-" + STAMP,
        "query": query,
        "targets": [v.user["id"] for v in (admin, chen, zhou)],
        "days": 1,
        "scheduled": False,
        "runTime": "09:00",
        "revision": 0,
    }
    lin.call("/reports", {**payload, "targets": [zhou.user["id"]]}, want=400)
    chen.call("/reports", {**payload, "targets": [lin.user["id"]]}, want=400)
    admin.call("/reports", {**payload, "query": plan(s["id"], ["cpa"])}, want=400)
    rep = admin.call("/reports", payload)
    path = "/reports/" + str(rep["id"])
    chen.call(path + "/run", {}, want=404)
    with concurrent.futures.ThreadPoolExecutor(3) as exe:
        runs = list(exe.map(lambda _: admin.call(path + "/run", {})["added"], range(3)))
    assert sorted(runs) == [0, 0, 3], runs

    def generated():
        rows = [d for d in admin.call("/deliveries?all=1") if d["reportId"] == rep["id"]]
        if len(rows) == 3 and all(d["status"] == "done" for d in rows):
            return rows
        if any(d["status"] in ("failed", "denied") for d in rows):
            raise AssertionError([(d["status"], d["detail"]) for d in rows])

    deliveries = wait(generated)
    by_id = {d["userId"]: d["id"] for d in deliveries}
    output = []
    for user in (admin, chen, zhou):
        did = by_id[user.user["id"]]
        obj = user.call("/deliveries/" + str(did))
        direct = user.call("/query", query)
        assert (
            obj["scope"] == direct["scope"] and obj["plan"]["from"] == YDAY and obj["rows"] == direct["rows"]
        )
        output.append(obj["total"]["spend"])
    approx(output[0], output[1] + output[2])
    for first, second in ((admin, chen), (chen, admin), (chen, zhou)):
        first.call("/deliveries/" + str(by_id[second.user["id"]]), want=404)
    assert all(d["userId"] == chen.user["id"] for d in chen.call("/deliveries?all=1"))
    payload.update(revision=rep["revision"], scheduled=True, runTime="00:00", targets=[admin.user["id"]])
    updated = admin.call(path, payload, "PUT")
    admin.call(path, payload, "PUT", 409)
    chen.call("/deliveries/" + str(by_id[chen.user["id"]]), want=403)

    def timed():
        return next(
            (
                d
                for d in admin.call("/deliveries")
                if d["reportId"] == rep["id"]
                and d["revision"] == updated["revision"]
                and d["status"] == "done"
            ),
            None,
        )

    item = wait(timed, 45, 1)
    assert admin.call(path + "/run", {})["added"] == 0
    admin.call(path, {**payload, "revision": updated["revision"], "scheduled": False}, "PUT")
    passed(
        "报表投递按接收人复算、并发幂等、撤销收件人、定时调度",
        manualCopies=len(deliveries),
        scheduledCopies=1,
        delivered=item["id"],
    )


def late_partition(admin, lin, chen, zhou):
    two_days = (TODAY - datetime.timedelta(days=2)).isoformat()
    rows = f"日期,部门,城市,销售额,订单量\n{YDAY},华东运营,杭州,0,2\n{two_days},华南运营,广州,123,11\n"
    source = admin.call("/sources", {"kind": "csv", "name": "模拟延迟-" + STAMP, "csv": rows})
    path = "/sources/" + str(source["id"])
    release(admin, admin.call(path + "/publish", {"revision": source["revision"], "spec": spec()}))
    report = admin.call(
        "/reports",
        {
            "name": "截止日期检查-" + STAMP,
            "query": plan(source["id"]),
            "targets": [chen.user["id"], zhou.user["id"]],
            "days": 1,
            "scheduled": False,
            "runTime": "09:00",
            "revision": 0,
        },
    )
    endpoint = "/reports/" + str(report["id"]) + "/run"
    assert admin.call(endpoint, {})["added"] == 2

    def status():
        jobs = [d for d in admin.call("/deliveries?all=1") if d["reportId"] == report["id"]]
        return {d["userId"]: d for d in jobs}

    wait(lambda: status()[zhou.user["id"]]["detail"] != "")
    jobs = status()
    early, late = jobs[chen.user["id"]], jobs[zhou.user["id"]]
    assert early["status"] == "done" and late["status"] == "queued" and "截止日" in late["detail"]
    assert chen.call("/deliveries/" + str(early["id"]))["total"]["sales"] == 0
    zhou.call("/deliveries/" + str(late["id"]), want=404)
    update = rows + f"{YDAY},华南运营,广州,99,10\n"
    release(
        admin,
        admin.call(path + "/refresh", {"revision": admin.call(path)["source"]["revision"], "csv": update}),
    )
    sql(
        MODE,
        f"UPDATE deliveries SET retry_at=now() WHERE id={int(late['id'])} AND status='queued'",
        "zhiheng",
    )
    wait(lambda: status()[zhou.user["id"]]["status"] == "done")
    assert zhou.call("/deliveries/" + str(late["id"]))["total"]["sales"] == 99
    assert admin.call(endpoint, {})["added"] == 0
    passed("部门迟到的数据不按零值投递，刷新后仅对缺失部门补送", zero=0, late=99)


def collaboration(admin, lin, chen, zhou):
    body = {
        "title": "受限指南" + STAMP,
        "body": "需要复核本部门异常投放 " + STAMP,
        "department": "华东运营",
        "level": "manager",
        "revision": 0,
    }
    chen.call("/documents", body, want=403)
    lin.call("/documents", {**body, "department": "*"}, want=403)
    doc = lin.call("/documents", body)
    term = {"query": STAMP}
    assert len(lin.call("/search", term)["items"]) == 1
    assert not chen.call("/search", term)["items"] and not zhou.call("/search", term)["items"]
    path = "/documents/" + str(doc["id"])
    changed = lin.call(path, {**body, "level": "member", "revision": doc["revision"]}, "PUT")
    assert len(chen.call("/search", term)["items"]) == 1
    assert not zhou.call("/search", term)["items"]
    lin.call(path, {"revision": doc["revision"]}, "DELETE", 409)
    lin.call(path, {"revision": changed["revision"]}, "DELETE")
    assert not admin.call("/search", term)["items"]
    create = {"assigneeId": chen.user["id"], "title": "复核任务 " + STAMP, "body": "复核仅限华东的指标"}
    lin.call("/tasks", {**create, "assigneeId": zhou.user["id"]}, want=403)
    task = lin.call("/tasks", create)
    path = "/tasks/" + str(task["id"])
    zhou.call(path, want=404)
    for user, action, stage in [
        (chen, "submit", "review"),
        (lin, "return", "returned"),
        (chen, "submit", "review"),
        (lin, "approve", "approved"),
    ]:
        payload = {"revision": task["revision"], "action": action, "body": action + "-QA"}
        if action == "submit":
            lin.call(path + "/transition", payload, want=403)
        else:
            chen.call(path + "/transition", payload, want=403)
        task = user.call(path + "/transition", payload)
        assert task["stage"] == stage
        user.call(path + "/transition", payload, want=409)
    assert [x["action"] for x in lin.call(path)["events"]] == [
        "create",
        "submit",
        "return",
        "submit",
        "approve",
    ]
    lin.call(path + "/transition", {"action": "cancel", "revision": task["revision"]}, want=403)
    assert admin.call("/events?q=task.approve")["total"] >= 1
    passed("文档角色与部门过滤、任务退回重提、提交与审批分离、审计")


def review_task(admin, lin, chen, zhou):
    s = live(admin)
    q = plan(s["id"], ["spend"], "c2")
    body = {
        "title": "复核取数-" + STAMP,
        "body": "按本人部门复核",
        "assigneeId": chen.user["id"],
        "query": q,
        "version": s["currentId"],
    }
    admin.call("/tasks", {**body, "query": plan(s["id"], ["cpa"])}, want=400)
    task = admin.call("/tasks", body)
    path = "/tasks/" + str(task["id"])
    assert "plan" not in task and "query" not in task
    a = admin.call(path + "/query", {})
    c = chen.call(path + "/query", {})
    assert a["scope"] == "全部部门" and c["scope"] == "华东运营"
    assert c["total"] == chen.call("/query", q)["total"] and c["total"] != a["total"]
    zhou.call(path + "/query", {}, want=404)
    text = "待验收原文-" + STAMP
    chen.call(path + "/transition", {"action": "submit", "body": text, "revision": 1})
    assert not admin.call("/search", {"query": text})["items"]
    approval = {"action": "approve", "publish": True, "revision": 2}
    chen.call(path + "/transition", approval, want=403)
    with concurrent.futures.ThreadPoolExecutor(3) as pool:
        results = list(
            pool.map(lambda _: admin.call(path + "/transition", approval, want=(200, 409)), range(3))
        )
    assert len([r for r in results if "documentId" in r]) == 1
    evidence = lin.call("/search", {"query": text, "answer": True})
    assert len(evidence["items"]) == 1 and evidence["quotes"] == [{"text": text, "citation": 1}]
    assert (
        not chen.call("/search", {"query": text})["items"]
        and not zhou.call("/search", {"query": text})["items"]
    )
    passed("问数发起复核，按查看者身份重算，验收前无文档，三次并发验收仅归档一份")


def users_test(admin, lin, chen, zhou):
    old, new = secrets.token_hex(16), secrets.token_hex(16)
    user = {
        "login": "u" + STAMP,
        "name": "临时成员",
        "department": "华东运营",
        "role": "member",
        "password": old,
        "active": True,
    }
    admin.call("/users", {**user, "department": "*"}, want=400)
    member = admin.call("/users", user)
    assert member["mustChange"] and "password" not in member and member["active"]
    assert member["id"] not in [v["id"] for v in lin.call("/users")]
    actor = Client().login(member["login"], old)
    actor.call("/sources", want=403)
    actor.call("/password", {"old": old, "new": old}, want=400)
    actor.call("/password", {"old": old, "new": new})
    actor.call("/me", want=401)
    actor.login(member["login"], new)
    q = plan(live(admin)["id"], ["spend"])
    assert actor.call("/query", q)["scope"] == "华东运营"
    item = actor.call("/ask", {"sourceId": q["sourceId"], "question": "昨天的投放消耗"})
    conversation = item["conversation"]["id"]
    path = "/users/" + str(member["id"])
    edit = {**user, "revision": actor.user["revision"], "department": "华南运营", "password": ""}
    current = admin.call(path, edit, "PUT")
    actor.call("/query", q, want=401)
    admin.call(path, edit, "PUT", 409)
    actor.login(member["login"], new)
    assert actor.call("/query", q)["scope"] == "华南运营"
    actor.call("/chats/" + str(conversation), want=404)
    admin.call(path, {**edit, "active": False, "revision": current["revision"]}, "PUT")
    actor.call("/me", want=401)
    actor.call("/login", {"login": member["login"], "password": new}, want=401)
    passed("成员首次改密、调岗旧会话失效、历史隔离、账号停用")


def restart(admin, lin, chen, zhou):
    queries = [
        plan(s["id"], [s["spec"]["metrics"][0]["key"]])
        for s in admin.call("/sources")["items"]
        if s["currentId"]
    ]
    before = [admin.call("/query", p)["total"] for p in queries]
    dc(MODE, "restart", "rill")

    def recovered():
        try:
            values = [admin.call("/query", p, want=(200, 403, 503, 429)).get("total") for p in queries]
            return values == before
        except OSError:
            return False

    wait(recovered, 150, 3)
    wait_ready(MODE)
    passed("单独重启 Rill 后自动重建，逐数据源对账", sources=len(before))


def production(mode="production"):
    guest = Client(mode)
    assert not guest.call("/info")["demo"]
    guest.call("/login", {"login": "admin", "demo": True}, want=403)
    guest.call("/users", want=401)
    key = directory(mode) / "secrets/.qa-password"
    if not key.exists():
        initial = settings(mode)["ZH_ADMIN_PASSWORD"]
        admin = Client(mode).login("admin", initial)
        assert admin.user["mustChange"] is True
        admin.call("/users", want=403)
        new = secrets.token_hex(18)
        admin.call("/password", {"old": initial, "new": new})
        key.write_text(new)
        key.chmod(0o600)
        admin.call("/login", {"login": "admin", "password": initial}, want=401)
    admin = Client(mode).login("admin", key.read_text().strip())
    assert admin.call("/sources")["items"] == [] and len(admin.call("/users")) == 1
    assert not admin.call("/documents") and not admin.call("/tasks")
    admin.call("/logout", {})
    admin.call("/me", want=401)
    passed("生产模式禁止演示身份、管理员首次改密、空库和注销")


if __name__ == "__main__":
    if sys.argv[1:] == ["production"]:
        production()
    else:
        users = fixture()
        for op in sys.argv[1:] or [
            "dashboard",
            "csv",
            "connections",
            "pg",
            "audiences",
            "cards",
            "reports",
            "calendar",
            "late",
            "collab",
            "review",
            "users",
            "restart",
        ]:
            {
                "dashboard": dashboard,
                "csv": csv_source,
                "pg": postgres,
                "connections": connections,
                "cards": cards,
                "audiences": audiences,
                "reports": reports,
                "calendar": calendar,
                "late": late_partition,
                "collab": collaboration,
                "review": review_task,
                "users": users_test,
                "restart": restart,
            }[op](*users)
