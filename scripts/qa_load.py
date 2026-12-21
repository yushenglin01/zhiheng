#!/usr/bin/env python3
"""A small fixed workload on synthetic, authenticated demo sessions. No external targets."""

import concurrent.futures as cf
import datetime
import json
import math
import threading
import time

from acceptance import MODE, fixture, live, passed, plan
from qa import ROOT, dc, settings

if not __debug__ or settings(MODE)["ZH_MODE"] != "demo":
    raise SystemExit("Only use the isolated demo fixture")
users = fixture()
s = live(users[0])
assert not users[0].call("/info")["model"] and s["rowCount"] == 2700
sid = s["id"]
metric = ["spend", "revenue", "roi", "installs"]
end = datetime.date.fromisoformat(s["to"])


def day(d):
    return (end - datetime.timedelta(days=d)).isoformat()


def resources():
    return (
        dc(MODE, "stats", "--no-stream", "--format", "{{.Name}} {{.MemUsage}}", quiet=True)
        .strip()
        .splitlines()
    )


def verify(user, result):
    assert result["version"] == s["currentId"]
    assert result["scope"] == ("全部部门" if user.user["role"] == "admin" else user.user["department"])
    assert result["total"]["spend"] > 0


def query(user):
    verify(user, user.call("/query", plan(sid, metric, "c2", day(13), day(0))))


def ask(user):
    v = user.call("/ask", {"sourceId": sid, "question": day(13) + "至" + day(0) + "各渠道投放消耗和充值收入"})
    verify(user, v["result"])


def home(user):
    user.call("/info")
    user.call("/me")
    with cf.ThreadPoolExecutor(3) as pool:
        a, b = pool.submit(user.call, "/sources"), pool.submit(user.call, "/users")
        assert a.result()["items"] and b.result()
        plans = [
            plan(sid, metric, "day", day(13), day(0)),
            plan(sid, metric, "", day(27), day(14)),
            plan(sid, metric, "c2", day(13), day(0)),
        ]
        results = list(pool.map(lambda q: user.call("/query", q), plans))
        for r in results:
            verify(user, r)


def bench(fn, n):
    barrier = threading.Barrier(n)

    def job(i):
        user = users[i % 4]
        barrier.wait(timeout=20)
        start = time.perf_counter()
        try:
            fn(user)
        except TimeoutError:
            return "timeout"
        except AssertionError as e:
            if "received 429" in str(e):
                return "busy"
            raise
        return (time.perf_counter() - start) * 1000

    with cf.ThreadPoolExecutor(n) as pool:
        outcomes = list(pool.map(job, range(20)))
    values = sorted(v for v in outcomes if isinstance(v, float))

    def p(q):
        return round(values[math.ceil(len(values) * q) - 1], 1) if values else None

    result = {
        "case": fn.__name__,
        "concurrency": n,
        "requests": len(outcomes),
        "ok": len(values),
        "429": outcomes.count("busy"),
        "timeouts": outcomes.count("timeout"),
        "p50ms": p(0.50),
        "p95ms": p(0.95),
    }
    print(json.dumps(result), flush=True)
    return result


stats = {"before": resources(), "results": []}
for fn in (query, ask, home):
    fn(users[0])
    for n in (1, 5, 20):
        stats["results"].append(bench(fn, n))
    stats[fn.__name__] = resources()
print(json.dumps(stats["home"]))
(ROOT / ".local/load.json").write_text(json.dumps(stats, indent=2))
if not all(v["ok"] == v["requests"] for v in stats["results"]):
    raise SystemExit("One or more requests were limited or timed out")
passed("合成负载测试中每项响应的身份、版本和非空金额均已核对")
