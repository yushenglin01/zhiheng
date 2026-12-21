#!/usr/bin/env python3
"""Restore synthetic QA data into a new, uniquely named Compose project and compare all sources."""

import secrets
import shutil
import subprocess

from acceptance import MODE, Client, passed, plan, wait
from qa_spaces import in_space, ensure
from qa_developer import issue, headers
import qa_recovery_cases
from qa import (
    ENV,
    INSTANCES,
    ROOT,
    dc,
    directory,
    install,
    project,
    settings,
    sql,
    wait_ready,
)

if not __debug__ or MODE!="amd64" or not project(MODE).startswith("zhiheng-qa-") or settings(MODE)["ZH_PORT"]!="8714" or settings(MODE)["ZH_MODE"] != "demo":
    raise SystemExit("Isolated synthetic QA project required")
target = "recovery-" + secrets.token_hex(5)
INSTANCES[target] = (8718, 230)


def run(mode, *args, fail=False):
    result = subprocess.run(list(args), cwd=directory(mode), env=ENV, text=True, capture_output=True)
    if (result.returncode == 0) == fail:
        raise AssertionError((result.returncode, result.stdout[-320:], result.stderr[-320:]))
    return result


def totals(c):
    def read_total(source):
        # The previous acceptance suite can consume the same demo account's
        # query budget. Wait for a new window only on read-only 429s.
        query = plan(source["id"], [source["spec"]["metrics"][0]["key"]], start=source["from"], end=source["to"])

        def read():
            result = c.call("/query", query, want=(200, 429))
            if "error" in result:
                return None
            return result

        return wait(read, limit=75, interval=3)["total"]

    return {
        s["id"]: read_total(s)
        for s in c.call("/sources")["items"]
        if s["currentId"]
    }


def differences(left,right,path="",limit=12):
    # Report field paths only. The synthetic source-id list is not confidential.
    if left==right:return []
    if type(left)!=type(right):return [path+" (type)"]
    if isinstance(left,dict):
        if left.keys()!=right.keys():return [path+" (keys)"]
        return [p for k in left for p in differences(left[k],right[k],path+"/"+k,limit)][:limit]
    if isinstance(left,list):
        if len(left)!=len(right):return [path+" (length)"]
        if path.endswith("/sources") and all(isinstance(v,int) for v in left+right):
            return [f"{path} {left} vs {right}"]
        return [p for i,(a,b) in enumerate(zip(left,right)) for p in differences(a,b,path+"/"+str(i),limit)][:limit]
    return [path]

def studio_facts(mode):
    # Compare hashes inside these two isolated demo databases, never dump bodies.
    tables=("ai_templates","ai_skill_versions","ai_flows","ai_flow_versions","ai_flow_runs",
            "ai_runs","ai_usage","ai_memories","knowledge_briefs")
    return {table:sql(mode, f"""SELECT count(*)::text||'/'||coalesce(md5(string_agg(row_value,',' ORDER BY row_value)),'')
        FROM (SELECT to_jsonb(t)::text AS row_value FROM {table} t) q;""","zhiheng") for table in tables}


def exercise():
    install(MODE)
    parent = directory(MODE) / "backups"
    parent.mkdir(exist_ok=True)
    old = Client().login()
    bot=next(x for x in old.call("/ai/agents")["items"] if x["code"]=="librarian")
    path=f"/ai/agents/{bot['id']}/memory"
    note=old.call(path,{"skillId":bot["skillId"],"kind":"question","body":"恢复验收 "+target,"days":7})
    doc=old.call("/documents")[0]
    brief=old.call("/knowledge/briefs",{"title":"专题恢复 "+target,
        "materials":[{"id":doc["id"],"revision":doc["revision"]}]})
    topic=f"/knowledge/briefs/{brief['id']}"
    seat=ensure(old,"测试空间甲")
    off=ensure(old,"恢复停用空间")
    old.call("/workspaces/"+str(off["id"])+"/status",{"revision":off["revision"],"enabled":False})
    nested=in_space(old,seat)
    left=totals(nested)
    original_token=issue(old,["search"])
    tenant_token=issue(nested,["search"])
    verify_recovery=qa_recovery_cases.seed(old,nested,seat["id"])
    before=studio_facts(MODE)
    src = run(MODE, "sh", "scripts/backup.sh", str(parent)).stdout.splitlines()[-1]
    expected = totals(old)
    cfg = directory(target) / ".env"
    oldkey = settings(MODE)["ZH_SECRET"]
    newkey = settings(target)["ZH_SECRET"]
    assert oldkey != newkey
    assert "Wrong ZH_SECRET" in run(target, "sh", "scripts/restore.sh", src, fail=True).stderr
    cfg.write_text(cfg.read_text().replace(newkey, oldkey))
    run(target, "sh", "scripts/restore.sh", src)
    assert sql(target, "SELECT count(*) FROM sessions;", "zhiheng") == "0"
    assert "not empty" in run(target, "sh", "scripts/restore.sh", src, fail=True).stderr
    run(target, "sh", "scripts/start.sh")
    wait_ready(target)
    new = Client(target)
    new.cookie, new.csrf = old.cookie, old.csrf
    new.call("/me", want=401)
    new.login()
    assert studio_facts(target)==before
    assert old.call("/workspaces")==new.call("/workspaces")
    in_space(new,off).call("/me",want=403)
    scoped=in_space(new,seat)
    assert scoped.call("/me")["user"]["spaceRole"]=="owner"
    assert wait(lambda: totals(scoped)==left,limit=80)
    for before_client,after_client,token in [(old,new,original_token),(nested,scoped,tenant_token)]:
        after_client.call("/search",{"query":"ROI"},headers=headers(token),want=401)
        assert next(t for t in after_client.call("/developer")["tokens"] if t["id"]==token["item"]["id"])["status"]=="revoked"
        assert next(t for t in before_client.call("/developer")["tokens"] if t["id"]==token["item"]["id"])["status"]=="active"
        before_client.call("/developer/tokens/"+str(token["item"]["id"]),{},"DELETE")
    passed("还原多空间、停用状态、独立取数与令牌在新库失效，原库不受影响")
    assert note in new.call(path+"?skillId="+str(bot["skillId"]))
    assert new.call(topic)==old.call(topic)
    assert totals(new) == expected
    for api in ("/reports", "/tasks", "/documents", "/users", "/cards"):
        assert len(new.call(api)) == len(old.call(api)), api
    for api in ("/system/roles", "/system/positions", "/system/departments", "/ai/skills", "/ai/agents", "/ai/tools", "/ai/models", "/ai/flows", "/knowledge/briefs"):
        restored, original = new.call(api), old.call(api)
        assert restored == original, (api, differences(restored,original))
    report=run(target,"sh","scripts/status.sh").stdout
    assert "post_blocked" in report and "agent_pending" in report
    assert "zh_space_"+str(seat["id"]) in report and "zh_space_"+str(off["id"]) in report
    assert original_token["token"] not in report and note["body"] not in report
    passed("运维状态按空间统计，包含停用空间，不显示凭证或个人正文")
    verify_recovery(target)
    assert "unused installation" in run(target, "sh", "scripts/restore.sh", src, fail=True).stderr
    old.call(topic,{"revision":brief["revision"]},"DELETE")
    old.call(f"/ai/memory/{note['id']}",{"revision":note["revision"]},"DELETE")
    passed("备份恢复、拒绝错误密钥及覆盖、会话清空、源数值与权限配置、9 张智能中心表和专题引用及个人记忆复核",sources=len(expected))


assert not directory(target).exists()
install(target)
try:
    exercise()
finally:
    assert (
        directory(target).parent == ROOT / ".local"
        and target.startswith("recovery-")
        and settings(target)["COMPOSE_PROJECT_NAME"] == project(target)
    )
    dc(target, "down", "--volumes", "--timeout", "18")
    shutil.rmtree(directory(target))
