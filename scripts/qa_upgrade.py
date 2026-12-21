"""Non-destructive upgrade and rollback rehearsal on disposable fixtures per supported release."""
import copy
import os
import secrets
import shutil
import subprocess
import time
import sys

from acceptance import Client, live, plan, passed, wait
from dist_config import IMAGES, distribution_compose
from qa import ENV, INSTANCES, ROOT, dc, directory, install, project, settings, sql, wait_ready

if not __debug__ or os.getenv("ZH_QA_ARCH")!="amd64":
    raise SystemExit("Use isolated amd64 test mode")
prior = sys.argv[1] if len(sys.argv) == 2 else "1.0.0"
assert prior in ("1.0.0", "1.1.0", "1.2.0", "1.3.0")
migrations = {"1.0.0": "6", "1.1.0": "10", "1.2.0": "14", "1.3.0": "33"}[prior]
old = f"zhiheng-platform:{prior}-amd64"
subprocess.run(["docker","image","inspect",old,IMAGES["APP"]],check=True,stdout=subprocess.DEVNULL)
token=secrets.token_hex(5)
source="recovery-before-"+token
fallback="recovery-revert-"+token
INSTANCES[source]=(8723,226)
INSTANCES[fallback]=(8724,225)
compose=distribution_compose()
original=compose.replace(IMAGES["APP"],old)
assert compose!=original

def command(mode,*args):
    return subprocess.run(list(args),cwd=directory(mode),env=ENV,check=True,text=True,capture_output=True).stdout.strip()

def db(mode,query):
    return sql(mode,query,"zhiheng")

columns = {}
def facts(mode):
    # Only checksums and counts inside the synthetic QA database.
    result={}
    tables=["users","documents","sources","snapshots","releases","conversations","messages","cards","tasks","reports","deliveries"]
    if prior != "1.0.0":
        tables.extend(["ai_models","ai_agents","ai_skills","ai_runs","access_roles","access_members"])
    if prior in ("1.2.0", "1.3.0"):
        tables.extend(["ai_templates","ai_skill_versions","ai_usage","ai_flows","ai_flow_versions","ai_flow_runs","ai_memories","knowledge_briefs"])
    if not columns:
        assert mode==source
        for row in db(mode, """SELECT table_name, string_agg(quote_ident(column_name),',' order by ordinal_position)
                  FROM information_schema.columns WHERE table_schema='public' GROUP BY table_name;""").splitlines():
            table, names=row.split("|",1)
            columns[table]=names
    # New columns are checked separately. Every original field and row is
    # compared, including password digests, identity, grants and timestamps.
    for table in tables:
        assert columns[table]
        result[table]=db(mode, f"select count(*)::text||'/'||coalesce(md5(string_agg(to_jsonb(t)::text,',' order by to_jsonb(t)::text)),'') from (select {columns[table]} from {table}) t;")
    return result

def exercise():
    dc(source,"up","-d","--pull","never")
    wait_ready(source)
    admin=Client(source).login()
    assert admin.call("/info")["version"]==prior
    s=wait(lambda:live(admin))
    actor=Client(source).login("chen")
    q=plan(s["id"],["spend"],"",s["from"],s["to"])
    money=actor.call("/query",q)["total"]
    actor.call("/ask",{"sourceId":s["id"],"question":"昨天投放消耗"})
    actor.call("/cards",{"version":s["currentId"],"title":"升级前看板","layout":"totals","query":q,"rolling":False})
    def rows(c):
        return [len(c.call(p)) for p in ("/cards","/chats","/tasks","/documents","/users")]
    if prior != "1.0.0":
        agent=next(row for row in admin.call("/ai/agents")["items"] if row["code"]=="analyst")
        run=admin.call(f"/ai/agents/{agent['id']}/run",{"key":secrets.token_hex(16),"sourceId":s["id"],"question":"昨天投放消耗"})
        run_path=f"/ai/runs/{run['id']}"
        legacy=wait(lambda: admin.call(run_path).get("answer"))
        assert "spend" in legacy["result"]["total"]
    if prior in ("1.2.0", "1.3.0"):
        saved=admin.call(f"/ai/agents/{agent['id']}/template",{"revision":agent["revision"],"name":"升级前私人模板"})
        librarian=next(x for x in admin.call("/ai/agents")["items"] if x["code"]=="librarian")
        memo=f"/ai/agents/{librarian['id']}/memory"
        note=admin.call(memo,{"skillId":librarian["skillId"],"kind":"question","body":"旧版业务口径","days":7})
        doc=admin.call("/documents")[0]
        brief=admin.call("/knowledge/briefs",{"title":"旧版核对资料","materials":[{"id":doc["id"],"revision":doc["revision"]}]})
        topic=f"/knowledge/briefs/{brief['id']}"
        article=admin.call(topic)
        step={"name":"渠道消耗","key":"daily","kind":"agent","agentId":agent["id"],"skillId":agent["skillId"],"question":"昨天投放消耗","sourceId":s["id"],"needs":[]}
        draft=admin.call("/ai/flows",{"draft":{"name":"旧版经营周报","nodes":[step]}})
        url=f"/ai/flows/{draft['id']}"
        flow=admin.call(url+"/publish",{"revision":draft["revision"]})
        def submit():
            job=admin.call(url+"/run",{"version":flow["version"],"key":secrets.token_hex(16)})
            def completed():
                row=next(x for x in admin.call("/ai/flow-runs") if x["id"]==job["id"])
                if row["state"]=="succeeded":
                    return f"/ai/flow-runs/{row['id']}"
                assert row["state"] in ("queued","running"),row["state"]
            return wait(completed,limit=45)
        prior_flow=submit()
        def answer(c,path):
            return c.call(path)["results"]["daily"]["answer"]["result"]["total"]
        flow_money=answer(admin,prior_flow)
        def verify_studio(c):
            tpl=next(x for x in c.call("/ai/templates") if x["id"]==saved["id"])
            assert tpl["available"] and not tpl.get("shared")
            assert any(x["id"]==note["id"] and x["body"]==note["body"] for x in c.call(memo+"?skillId="+str(librarian["skillId"])))
            assert c.call(topic)["readings"]==article["readings"]
            assert answer(c,prior_flow)==flow_money
    before=rows(actor)
    expected=facts(source)
    versions=db(source,"SELECT count(*) FROM schema_versions;")
    backup=command(source,"sh","scripts/backup.sh",str(directory(source)/"backups")).splitlines()[-1]
    assert versions==migrations and int(expected["cards"].split("/")[0])>0
    passed(prior+" 合成数据、问数、看板和离线备份",tables=len(expected))
    (directory(source)/"compose.yaml").write_text(compose)
    start=time.monotonic()
    # Exercise the documented upgrade path. The old database existed before
    # workspace provisioning was introduced and has no tenant schemas yet.
    assert db(source,"SELECT count(*) FROM pg_namespace WHERE nspname ~ '^zh_space_[1-8]$';")=="0"
    command(source,"sh","scripts/start.sh")
    wait_ready(source)
    slots_sql="""SELECT count(*) FROM pg_namespace n WHERE nspname ~ '^zh_space_[1-8]$'
        AND pg_get_userbyid(nspowner)='zhiheng' AND obj_description(n.oid,'pg_namespace')='zhiheng workspace slot';"""
    assert db(source,slots_sql)=="8"
    assert actor.call("/info")["version"]=="1.4.0"
    assert int(db(source,"SELECT count(*) FROM schema_versions;"))==len(list((ROOT / "internal/store/migrations").glob("*.sql")))
    assert db(source,"SELECT count(*) FROM users u JOIN access_members m ON u.id=m.user_id JOIN access_roles r ON r.id=m.role_id WHERE u.role<>r.code;")=="0"
    assert db(source,"SELECT count(*) FROM access_members;")==db(source,"SELECT count(*) FROM users;")
    assert db(source,"SELECT count(*) FROM users WHERE space_id<>0 OR space_role<>'';")=="0"
    assert db(source,"SELECT count(*) FROM workspace_members;")=="0"
    assert db(source,"SELECT count(*) FROM workspaces;")=="0"
    checked=facts(source)
    assert expected==checked,[k for k in expected if expected[k]!=checked[k]]
    assert rows(actor)==before
    assert actor.call("/query",q)["total"]==money
    assert len(admin.call("/system/roles"))>=3
    actor.call("/system/roles",want=403)
    actor.call("/query",{**q,"export":True},want=403)
    if prior != "1.0.0":
        assert admin.call(run_path)["answer"] == legacy
        assert admin.call("/ai/skills/"+str(agent["skillId"])+"/versions")[0]["revision"]==1
        passed("已有员工及问数结果仍可读取，技能有初始版本")
    passed("原表内容一致、旧会话与账号权限保留、Rill 对账",seconds=round(time.monotonic()-start,1),tables=len(expected))
    dc(source,"restart","app")
    wait_ready(source)
    assert expected==facts(source) and rows(actor)==before
    assert db(source,"SELECT count(*) FROM access_members;")==db(source,"SELECT count(*) FROM users;")
    passed("重复启动不重复迁移或授权")
    space=admin.call("/workspaces",{"name":"升级后隔离空间","description":"验证新增空间不继承默认业务数据"})
    nested=copy.copy(admin)
    nested.api_prefix="/w/"+str(space["id"])
    assert nested.call("/me")["user"]["spaceRole"]=="owner"
    assert not nested.call("/sources")["items"]
    assert not nested.call("/cards")
    command(source,"sh","scripts/start.sh")
    assert db(source,slots_sql)=="8"
    assert nested.call("/me")["user"]["spaceId"]==space["id"]
    assert expected==facts(source) and rows(actor)==before
    assert actor.call("/query",q)["total"]==money
    passed("部署脚本初始化 8 个空空间，创建后不继承默认源和看板，重复启动原数据与旧账号取数保持一致")
    if prior in ("1.2.0", "1.3.0"):
        verify_studio(admin)
        assert answer(admin,submit())==flow_money
        assert not any(x.get("id")==saved["id"] and not x.get("builtin") for x in admin.call("/ai/library"))
        passed("旧私人模板不共享、旧知识专题和记忆仍可读、已发布工作流仍能按原版本执行")
    f=directory(fallback)/".env"
    f.write_text(f.read_text().replace(settings(fallback)["ZH_SECRET"],settings(source)["ZH_SECRET"]))
    command(fallback,"sh","scripts/restore.sh",backup)
    assert db(fallback,"SELECT count(*) FROM sessions;")=="0"
    dc(fallback,"up","-d","--pull","never")
    wait_ready(fallback)
    restored_facts=facts(fallback)
    assert expected==restored_facts, [k for k in expected if expected[k]!=restored_facts[k]]
    # Logging in changes the user row's updated_at timestamp.
    restored=Client(fallback).login("chen")
    assert restored.call("/info")["version"]==prior
    assert db(fallback,"SELECT count(*) FROM schema_versions;")==migrations
    assert rows(restored)==before, (rows(restored),before)
    assert restored.call("/query",q)["total"]==money
    if prior in ("1.2.0", "1.3.0"):
        verify_studio(Client(fallback).login())
    passed("升级前备份恢复至单独 "+prior+" 实例、会话隔离、逐表及指标复核")

created=[]
try:
    for x in (source,fallback):
        assert not directory(x).exists()
        install(x)
        (directory(x)/"compose.yaml").write_text(original)
        assert settings(x)["ZH_MODE"]=="demo"
        created.append(x)
    exercise()
finally:
    for x in reversed(created):
        assert directory(x).parent==ROOT/".local" and x.endswith(token) and settings(x)["COMPOSE_PROJECT_NAME"]==project(x)
        dc(x,"down","--volumes","--timeout","18")
        shutil.rmtree(directory(x))
