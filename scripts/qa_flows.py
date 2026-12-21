"""Workflow integration tests on an isolated, disposable Rill/PG fixture."""
from concurrent.futures import ThreadPoolExecutor
import io
import json
import xml.etree.ElementTree as ET
import zipfile
import secrets

from acceptance import Client, MODE, STAMP, live, passed, plan, wait
from qa import dc, project, settings, sql, wait_ready
from qa_ai import definition, start as start_agent

if not __debug__ or MODE != "amd64" or not project(MODE).startswith("zhiheng-qa-") or settings(MODE)["ZH_MODE"]!="demo" or settings(MODE)["ZH_PORT"]!="8714":
    raise SystemExit("Run on isolated QA only")


def db(statement):
    return sql(MODE,statement,"zhiheng")


def prepare(admin,code,codes,scope,extra=None):
    role=admin.call("/system/roles",definition(code,grant={"scope":scope,"clearance":"member","codes":codes}))
    ids=[role["id"]]
    if extra:
        second=admin.call("/system/roles",definition(code+"b",grant={"scope":"department","clearance":"member","codes":extra}))
        ids.append(second["id"])
    initial=secrets.token_hex(16)
    password=secrets.token_hex(16)
    data={"login":code+STAMP,"name":"流程测试"+code+STAMP,"roleIds":ids,"password":initial,"department":"华东运营","active":True}
    created=admin.call("/users",data)
    c=Client().login(data["login"],initial)
    c.call("/password",{"old":initial,"new":password})
    c.login(data["login"],password)
    def restrict():
        admin.call(f"/users/{created['id']}",{**data,"revision":c.user["revision"],"password":"","limits":{"agents":[]}},"PUT")
        c.call("/ai/flows",want=401)
        c.login(data["login"],password)
    return c,restrict


def save(c,draft):
    f=c.call("/ai/flows",{"draft":draft})
    path=f"/ai/flows/{f['id']}"
    assert f["dirty"] and not f["enabled"]
    v=c.call(path+"/publish",{"revision":f["revision"]})
    assert v["version"]==1 and v["enabled"] and not v["dirty"]
    return v,path


def start(c,f,key=None,want=200):
    return c.call(f"/ai/flows/{f['id']}/run",{"version":f["version"],"key":key or secrets.token_hex(12)},want=want)


def runpath(x):
    return f"/ai/flow-runs/{x['id']}"


def finish(c,run,expected="succeeded"):
    def poll():
        row=next(x for x in c.call("/ai/flow-runs") if x["id"]==run["id"])
        if row["state"]==expected:
            return row
        assert row["state"] in ("queued","running","delivering","review"),row
    return wait(poll,limit=45)


def check():
    a=Client().login()
    other=Client().login("chen")
    other.call("/ai/flows",want=403)
    base=["ai:flow:view","ai:agent:view","ai:agent:run","ai:run:view","ai:run:cancel","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"]
    export=["ai:flow:export","bi:query:export"]
    owner,revoke_owner=prepare(a,"leader",base+export+["ai:flow:edit","ai:flow:publish","ai:flow:run","ai:flow:review","ai:flow:send","ai:flow:schedule","ai:flow:hook"],"all")
    target,revoke_target=prepare(a,"audience",base+["ai:flow:receive"],"department")
    sid=live(a)["id"]
    agents=owner.call("/ai/agents")["items"]
    first=next(x for x in agents if x["code"]=="analyst")
    second=next(x for x in agents if x["code"]=="librarian")
    data={"name":"渠道消耗","key":"daily","kind":"agent","agentId":first["id"],"skillId":first["skillId"],"sourceId":sid,"question":"昨天投放消耗","needs":[]}
    docs={"name":"核对口径","key":"docs","kind":"agent","agentId":second["id"],"skillId":second["skillId"],"question":"投放 ROI 如何计算？","needs":[]}
    join={"key":"join","name":"汇总周报","kind":"merge","needs":["daily","docs"]}
    approval={"key":"approval","name":"双人复核","kind":"approval","needs":["join"]}
    send={"key":"send","name":"站内送达","kind":"delivery","needs":["approval"]}
    spec={"name":"经营周报"+STAMP,"recipients":[target.user["id"]],"nodes":[data,docs,join,approval,send]}
    ids=[x["id"] for x in owner.call("/ai/flows/recipients")]
    assert target.user["id"] in ids and other.user["id"] not in ids
    target.call("/ai/flows",{"draft":spec},want=403)
    for bad in [[data,docs,join,{**send,"needs":["join"]}],[data,{**data,"key":"cycle","needs":["cycle"]}]]:
        owner.call("/ai/flows",{"draft":{**spec,"nodes":bad}},want=400)
    before=owner.call("/ai/flows")
    check=owner.call("/ai/flows/preflight",spec)
    assert check["nodes"]==5 and check["recipients"]==1 and owner.call("/ai/flows")==before
    owner.call("/ai/flows/preflight",{**spec,"recipients":[other.user["id"]]},want=(400,403))
    target.call("/ai/flows/preflight",spec,want=403)
    passed("工作流预检不写入草稿，不放宽发布或接收人授权")
    v,path=save(owner,spec)
    owner.call(path+"/publish",{"revision":1},want=409)
    owner.call(path,{"revision":v["revision"]},"DELETE",400)
    assert owner.call(path+"/versions")[0]["spec"]["name"]==spec["name"]
    assert not target.call("/ai/flows")
    passed("工作流授权、校验、版本冲突、禁止绕过审批和删除已发布版本")

    key=secrets.token_hex(16)
    with ThreadPoolExecutor(3) as pool:
        copies=list(pool.map(lambda _:start(owner,v,key),range(3)))
    assert len({x["id"] for x in copies})==1
    x=copies[0]
    url=runpath(x)
    finish(owner,x,"review")
    owner.call(url+"/export?format=xlsx",want=409)
    view=owner.call(url)
    assert len(view["summary"])==2 and view["run"]["progress"]["join"]["state"]=="succeeded"
    origin=view["results"]["daily"]
    assert origin["answer"]["result"]["total"]==a.call("/query",plan(sid,["spend"]))["total"]
    for result in view["results"].values():
        rid=result["run"]["id"]
        owner.call(f"/ai/runs/{rid}",want=404)
        owner.call(f"/ai/runs/{rid}/stream",want=404)
        assert rid not in [x["id"] for x in owner.call("/ai/runs")]
    start_agent(owner,first,"按渠道呢",sourceId=sid,previousId=origin["run"]["id"],want=409)
    self_review={"decision":"approve","reason":"同意投递"}
    owner.call(url+"/review",self_review,want=403)
    target.call(url,want=404)
    assert not target.call("/ai/flow-runs?tab=inbox")
    assert any(y["id"]==x["id"] for y in a.call("/ai/flow-runs?tab=review"))
    review=a.call(url+"?review=1")
    assert review["canReview"] and "intent" in review and not review.get("results") and "summary" not in review
    assert "total" not in json.dumps(review) and "progress" in review["run"] and review["run"]["progress"] is None
    a.call(url+"/review",self_review)
    a.call(url+"/review",self_review,want=409)
    finish(owner,x)
    receipts=target.call("/ai/flow-runs?tab=inbox")
    assert len(receipts)==1
    result=target.call(runpath(receipts[0]))
    assert not result["spec"]["recipients"] and "recipients" not in result
    assert result["results"]["docs"]["answer"]["evidence"]["items"]
    received=result["results"]["daily"]
    amount=received["answer"]["result"]["total"]
    assert amount==other.call("/query",plan(sid,["spend"]))["total"]
    assert amount!=origin["answer"]["result"]["total"]
    assert received["answer"]["result"]["scope"]=="华东运营"
    owner.call(runpath(receipts[0]),want=404)
    assert db(f"SELECT count(*) FROM ai_runs WHERE flow_run_id={x['id']};")=="2"
    passed("并行取数与知识检索、并发幂等、子任务隔离、双人复核、收件人独立 Rill 对账")

    check_files(a,owner,target,receipts,base,data,docs,join,export,url,origin["answer"]["result"]["total"]["spend"])
    extra_checks(a,owner,target,revoke_owner,revoke_target,v,path,spec,receipts,data,docs,join)


def check_files(a,owner,target,receipts,base,data,docs,join,export,url,total):
    target.call(runpath(receipts[0])+"/export?format=docx",want=403)
    a.call(url+"/export?format=xlsx",want=404)
    owner.call(url+"/export?format=html",want=400)
    owner.call(url+"/export?format=docx&review=1",want=400)
    for suffix in ["docx","xlsx","pptx"]:
        body=owner.call(url+"/export?format="+suffix,raw=True)
        with zipfile.ZipFile(io.BytesIO(body)) as z:
            assert not z.testzip()
            tree={name:ET.fromstring(z.read(name)) for name in z.namelist()}
            assert "[Content_Types].xml" in tree
            assert all("TargetMode" not in node.attrib and not node.tag.endswith("}f") for root in tree.values() for node in root.iter())
            content=" ".join("".join(root.itertext()) for root in tree.values())
            assert "游戏投放指标口径" in content and "经营周报" in content
            if suffix=="pptx":
                assert "ppt/presentation.xml" in tree and f"{total:.2f}" in content
                assert len(tree["ppt/presentation.xml"].findall(".//{*}sldId"))>=3
            elif suffix=="docx":
                assert "word/document.xml" in tree and f"{total:.2f}" in content
            else:
                values=tree["xl/worksheets/sheet2.xml"].findall(".//{*}v")
                assert float(values[0].text)==total
    codes=base+["ai:flow:run","ai:flow:publish","ai:flow:edit"]
    narrow,_=prepare(a,"split",codes,"all",codes+export)
    draft={"name":"跨角色导出测试"+STAMP,"nodes":[data,docs,join]}
    flow,_=save(narrow,draft)
    run=start(narrow,flow)
    finish(narrow,run)
    assert narrow.call(runpath(run))["results"]["daily"]["answer"]["result"]["total"]["spend"]==total
    for suffix in ("docx","xlsx","pptx"):
        response=narrow.call(runpath(run)+"/export?format="+suffix,want=403)
        assert "导出范围" in response["error"]
    passed("按任务授权导出 Word、Excel 和 PowerPoint，核对金额、知识引用与完整文件，拒绝待审、跨用户及宽读窄导")

def extra_checks(a,owner,target,revoke_owner,revoke_target,v,path,spec,receipts,data,docs,join):
    gate={"key":"cost","name":"消耗门槛","kind":"gate","needs":["daily"],"metric":"spend","operator":"gt","value":0}
    yes={**docs,"needs":["cost"],"branch":"yes"}
    no={**docs,"needs":["cost"],"branch":"no","key":"none","question":"不应查询此内容"}
    conditional={"name":"指标条件"+STAMP,"nodes":[data,gate,yes,no,{**join,"needs":["docs","none"]}]}
    cond,_=save(owner,conditional)
    r=start(owner,cond)
    state=finish(owner,r)
    assert state["progress"] is None
    result=owner.call(runpath(r))
    progress=result["run"]["progress"]
    assert progress["cost"]["branch"]=="yes" and progress["none"]["state"]=="skipped"
    assert not result["results"].get("none")
    assert db(f"select count(*) from ai_runs where flow_run_id={r['id']} and started_at is not null;")=="2"
    follow={**data,"key":"detail","name":"明细","needs":["daily"],"follow":True,"question":"按渠道呢"}
    follow_v,follow_path=save(owner,{"name":"连续问数"+STAMP,"nodes":[data,follow]})
    job=start(owner,follow_v)
    finish(owner,job)
    fr=owner.call(runpath(job))
    assert fr["results"]["detail"]["answer"]["result"]["plan"]["group"]=="c2"
    assert fr["results"]["daily"]["answer"]["result"]["total"]==fr["results"]["detail"]["answer"]["result"]["total"]
    passed("条件分支跳过未执行、分支汇合与受控连续问数")

    anonymous=Client()
    inbound=f"/triggers/{follow_v['id']}"
    payload={"eventId":secrets.token_hex(10)}
    anonymous.call(inbound,payload,want=403)
    cred=owner.call(follow_path+"/token",{"revision":follow_v["revision"]})
    headers={"Authorization":"Bearer "+cred["token"]}
    anonymous.call(inbound,{**payload,"question":"改变问题"},headers=headers,want=400)
    first=anonymous.call(inbound,payload,headers=headers)
    again=anonymous.call(inbound,payload,headers=headers)
    assert first==again and set(first)=={"id","accepted"}
    assert cred["token"] not in json.dumps(owner.call("/ai/flows"))
    next_cred=owner.call(follow_path+"/token",{"revision":cred["revision"]})
    anonymous.call(inbound,payload,headers=headers,want=403)
    owner.call(follow_path+"/token",{"revision":next_cred["revision"],"revoke":True})
    anonymous.call(inbound,payload,headers={"Authorization":"Bearer "+next_cred["token"]},want=403)
    finish(owner,first)
    passed("限定单个发布版本的内网触发、事件去重、拒绝额外字段、轮换和撤销令牌")

    # On this disposable database, simulate a missed occurrence and an
    # interrupted local read without resetting, migrating or re-seeding data.
    scheduled,sp=save(owner,{"name":"晨间核对"+STAMP,"nodes":[data],"schedule":{"kind":"weekly","weekday":1,"at":"08:30"}})
    assert scheduled["nextAt"]
    pending=start(owner,v)
    finish(owner,pending,"review")
    dc(MODE,"stop","--timeout","20","app")
    try:
        db(f"update ai_flows set next_at=now()-interval '1 minute' where id={scheduled['id']} and owner_id={owner.user['id']};")
        # The simulated interrupted task is a synthetic, unsubmitted
        # copy of a local read. It has no tool, vendor or remote model.
        original_id=job["id"]
        new_id=int(db(f"""insert into ai_flow_runs(flow_id,version,owner_id,user_revision,title,run_key,trigger_kind,state,progress,request_id,next_check)
            select flow_id,version,owner_id,user_revision,title,'manual-restart-{STAMP}',trigger_kind,'running',
            '{{"daily":{{"state":"running"}},"detail":{{"state":"waiting"}}}}'::jsonb,'restart-{STAMP}',now()
            from ai_flow_runs where id={original_id} and owner_id={owner.user['id']} returning id;"""))
        cols="user_id,user_revision,agent_id,agent_revision,model_revision,skill_id,skill_revision,tool_revision,provider_version,execution_input,kind,agent_name,model_name,skill_name,source_id,release_id,question,flow_step"
        db(f"""insert into ai_runs ({cols},public_key,flow_run_id,flow_wait,state,request_id)
        select {cols},'workflow:restart-{STAMP}-'||flow_step,{new_id},flow_step='detail',
        case flow_step when 'daily' then 'running' else 'queued' end,'restart-{STAMP}'
        from ai_runs where flow_run_id={original_id} and user_id={owner.user['id']};""")
    finally:
        dc(MODE,"start","app")
        wait_ready(MODE)
    rescheduled=wait(lambda:next((x for x in owner.call("/ai/flow-runs") if x["flowId"]==scheduled["id"]),None))
    assert rescheduled["trigger"]=="schedule"
    finish(owner,rescheduled)
    finish(owner,{"id":new_id})
    assert db(f"select count(*) from ai_runs where flow_run_id={new_id} and flow_recovered;")=="1"
    assert db(f"select count(*) from ai_flow_runs where flow_id={scheduled['id']};")=="1"
    finish(owner,pending,"review")
    a.call(runpath(pending)+"/review",{"decision":"reject","reason":"重复请求"})
    finish(owner,pending,"rejected")
    assert len(target.call("/ai/flow-runs?tab=inbox"))==1
    paused=owner.call(sp+"/pause",{"revision":scheduled["revision"]})
    assert not paused["enabled"] and not paused.get("nextAt")
    start(owner,scheduled,want=409)
    passed("真实重启保留审批、模拟中断恢复一次、到期任务只触发一次、驳回不投递、停用")

    obsolete=start(owner,v)
    finish(owner,obsolete,"review")
    edited=owner.call(path,{"revision":v["revision"],"draft":{**spec,"name":"下一版本"+STAMP}},"PUT")
    assert edited["dirty"] and edited["version"]==1 and edited["enabled"]
    assert owner.call(runpath(obsolete))["spec"]["name"]==spec["name"]
    current=owner.call(path+"/publish",{"revision":edited["revision"]})
    assert current["version"]==2
    start(owner,v,want=409)
    a.call(runpath(obsolete)+"/review",{"decision":"approve","reason":"旧版"},want=409)
    rejected=start(owner,current)
    finish(owner,rejected,"review")
    revoke_target()
    a.call(runpath(rejected)+"/review",{"decision":"approve","reason":"已撤权"},want=409)
    assert not target.call("/ai/flow-runs?tab=inbox")
    target.call(runpath(receipts[0]),want=404)
    owner.call(runpath(rejected)+"/cancel",{})
    owner.call(runpath(rejected)+"/cancel",{},want=409)
    finish(owner,rejected,"cancelled")
    revoke_owner()
    start(owner,current,want=403)
    passed("草稿不改变线上版、拒绝过期审批、撤权后拒投、隐藏历史与取消去重")


if __name__=="__main__":
    check()
