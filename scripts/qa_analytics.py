"""Exercise historical grouping limits and alert dispatch with real Rill on a fresh fixture."""
import concurrent.futures
import copy
import datetime
import os
import secrets
import shutil
import statistics
import time

from acceptance import Client, TODAY, metric, passed, release, wait
from qa import INSTANCES, dc, directory, project, settings, up


def exercise(mode):
    admin, member = Client(mode).login(), Client(mode).login("chen")
    end = TODAY - datetime.timedelta(days=5)

    def day(i):
        return (end - datetime.timedelta(days=i)).isoformat()

    def payload(extra=0):
        return "day,dept,city,amount,channel,game\n" + "".join(
            f"{day(i)},华东运营,城市{j},1,广告,海岛\n"
            for i in range(-extra, 28) for j in range(501 if i > 10 else 500 if i == 10 else 2)
        )

    model = {
        "dateField": "c0", "deptField": "c1",
        "dimensions": [{"key": k, "name": name, "level": "member"}
                       for k, name in [("c2", "城市"), ("c4", "渠道"), ("c5", "游戏")]],
        "metrics": [metric("sales", "销售额", "c3")],
    }
    refs = []
    for index in range(2):
        item = admin.call("/sources", {"kind": "csv", "csv": payload(index), "name": f"经营测试{index}"})
        path = f"/sources/{item['id']}"
        draft = admin.call(path + "/draft", {"revision": item["revision"], "spec": model}, "PUT")
        version = release(admin, admin.call(path + "/publish", {"revision": draft["revision"], "spec": model}))
        refs.append({"id": item["id"], "version": version["id"]})
    plan = {
        "sources": refs, "match": "strict", "title": "历史高基数", "from": day(4), "to": day(0),
        "compare": True, "metrics": ["s1_sales", "s2_sales"],
        "links": [{"name": dim["name"], "fields": [dim["key"]] * 2} for dim in model["dimensions"]],
    }
    # Ordinary displays must still reject over 500 categories.
    boundary = admin.call("/dashboards/run", {**plan, "compare": False, "from": day(10)})
    assert boundary["result"]["total"] == {"s1_sales": 520, "s2_sales": 520}
    bad = admin.call("/dashboards/run", {**plan, "compare": False, "from": day(12)}, want=400)
    assert "500" in bad["error"], bad
    source = f"/sources/{refs[0]['id']}"
    def current():
        return admin.call(source)["source"]
    revision = current()["revision"]
    config = {"revision": revision, "freshness": {"warnHours": 8, "stopHours": 24}}
    member.call(source + "/freshness", config, "PUT", 403)
    admin.call(source + "/freshness", {**config, "freshness": {"warnHours": 8, "stopHours": 7}}, "PUT", 400)
    admin.call(source + "/freshness", config, "PUT")
    admin.call(source + "/freshness", config, "PUT", 409)
    data = admin.call("/dashboards/run", plan)
    assert data["result"]["total"] == {"s1_sales": 10, "s2_sales": 10}
    assert len(data["delays"]) == 1 and data["delays"][0]["blocked"]
    before = current()
    assert before["lastReadAt"] and before["stopHours"] == 24
    passed("跨来源汇总、展示上限、时效权限与过期版本拒绝")
    durations = []
    for rolling in (True, False):
        saved = admin.call("/dashboards", {"plan": plan, "rolling": rolling})
        path = f"/dashboards/{saved['id']}"
        request = {"sources": refs, "generation": saved["generation"],
                   "policy": {"metric": "s1_sales", "limit": 10, "direction": "down", "horizon": 7, "target": 5}}
        def analyze(_):
            client = copy.copy(admin)
            start = time.perf_counter()
            reply = client.call(path + "/analysis", request, want=(200, 429))
            if client.last_status == 429:
                return None
            result = reply["insight"]
            assert result["main"]["current"] == result["main"]["previous"] == 10
            assert len(result["outlook"]["history"]) == 28 and len(result["outlook"]["future"]) == 7, result["notes"]
            assert result["status"] == "alert" and result["to"] == day(0)
            timing = dict(chunk.split(";dur=") for chunk in client.server_timing.split(", "))
            assert set(timing) == {"queue", "fetch", "merge", "model"}
            stages = {k: float(v) for k, v in timing.items()}
            assert stages["fetch"] > 0 and stages["merge"] > 0 and stages["model"] == 0
            return {"total": round(1000 * (time.perf_counter() - start)), **stages}

        elapsed = analyze(0)
        assert elapsed is not None
        durations.append(elapsed["total"])
        if rolling:
            with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
                # Two evaluations per analysis. Keep the two waves inside
                # the same actor's 36/min budget including later checks.
                samples = list(pool.map(analyze, range(8)))
            ok = [ms for ms in samples if ms is not None]
            assert len(ok) == len(samples), {"requests": len(samples), "429": len(samples)-len(ok)}
            passed("跨来源经营分析并发", concurrency=4, requests=len(samples), limited=len(samples)-len(ok),
                   medianMs={k: round(statistics.median(row[k] for row in ok), 2) for k in elapsed},
                   samplesMs=[row["total"] for row in ok])
        m = admin.call(path + "/monitors", {**request, "assigneeId": member.user["id"]})

        def checked():
            item = next(r for r in admin.call("/monitors") if r["id"] == m["id"])
            if item.get("lastError"):
                raise AssertionError(item["lastError"])
            return item if item.get("lastCheck") and not item.get("pending") else None

        info = wait(checked, limit=120)
        check = info["lastCheck"]
        assert info["dataTo"] == day(0) and check["to"] == day(0)
        assert bool(info.get("delays")) == rolling
        if rolling:
            paused = m
            assert check["dispatch"] == "delayed" and not check.get("taskId")
        else:
            assert check["dispatch"] == "created" and check["taskId"]
        admin.call(f"/monitors/{m['id']}/control", {"version": m["version"], "action": "run"})
        assert len(wait(checked)["history"]) == 1
        passed("滚动看板延迟拦截新派单" if rolling else "固定区间可派单，重复检查不重复创建")
    # Publish fresh dates on both sides of the join. The scheduled check
    # should catch up once, with the same task on a second manual run.
    for ref in refs:
        target = f"/sources/{ref['id']}"
        revision = admin.call(target)["source"]["revision"]
        release(admin, admin.call(target + "/refresh", {"revision": revision, "csv": payload(5)}))
    assert current()["lastReadAt"] > before["lastReadAt"]
    control = f"/monitors/{paused['id']}/control"

    def recovered():
        entry = next(r for r in admin.call("/monitors") if r["id"] == paused["id"])
        return entry if entry.get("lastCheck", {}).get("to") == day(-5) and not entry.get("pending") else None

    for attempt in range(2):
        admin.call(control, {"version": paused["version"], "action": "run"})
        entry = wait(recovered)
        assert not entry.get("delays") and entry["lastCheck"]["dispatch"] == "created", entry
        assert len(entry["history"]) == 2 and entry["lastCheck"]["taskId"]
        if attempt == 0:
            task_id = entry["lastCheck"]["taskId"]
        else:
            assert entry["lastCheck"]["taskId"] == task_id
    passed("业务日期追平后恢复派单，重复检查仅有一项任务")
    passed("501 组历史、28 日序列和 7 个预测点", calls=len(durations),
           medianMs=statistics.median(durations), samplesMs=durations)


if __name__ == "__main__":
    if not __debug__ or os.getenv("ZH_QA_ARCH") != "amd64":
        raise SystemExit("Use make analytics-test")
    instance = "recovery-analytics-" + secrets.token_hex(5)
    INSTANCES[instance] = (8735, 212)
    root = directory(instance)
    assert not root.exists()
    try:
        up(instance)
        exercise(instance)
    finally:
        if (root / ".env").exists() and settings(instance)["COMPOSE_PROJECT_NAME"] == project(instance):
            dc(instance, "down", "--volumes", "--timeout", "15")
            shutil.rmtree(root)
