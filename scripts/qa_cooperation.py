"""Conversation-bound plans and immutable artifacts on the disposable QA schema."""
import json
import secrets

from acceptance import Client, STAMP, live, passed
from qa_ai import start, finish
from qa_flows import prepare
from qa_teams import await_state


def run():
    a = Client().login()
    other,_ = prepare(a,"coop",["ai:agent:view","ai:agent:run","ai:run:view","ai:plan:view","ai:plan:run","ai:goal:view","ai:goal:run","bi:query:execute","bi:ask:execute"],"department")
    emps = {x["code"]: x for x in a.call("/ai/agents")["items"]}
    who = emps["analyst"]
    source = live(a)["id"]
    seed = start(a, who, "昨天投放消耗", sourceId=source)
    finish(a, seed)
    foreign = start(other, who, "昨天投放消耗", sourceId=source)
    finish(other, foreign)
    def action(url, b, op, want=200, **kw):
        return a.call(url+"/action", {"revision": b["revision"], "action": op, **kw}, want=want)
    def task(e,q,**kw):
        return dict(agentId=e["id"], skillId=e["skillId"], title=e["name"], question=q, **kw)
    jobs = [task(who,"昨天投放消耗",sourceId=source),task(emps["librarian"],"ROI如何计算")]
    base = dict(parentRunId=seed["id"], goal="核对指标", title="会话协作"+STAMP, key=secrets.token_hex(16))
    proposal = dict(**base, options=[dict(task=job,required=True) for job in jobs],
                    runtime="local",mode="plan",maxActions=2,review=True)
    p = "/ai/plans"
    a.call(p, {**proposal,"parentRunId":foreign["id"]},want=404)
    b = a.call(p, proposal)
    assert a.call(p,proposal)["id"]==b["id"]
    assert b["parentRunId"]==seed["id"] and b["parentAgentId"]==who["id"]
    url = p+"/"+str(b["id"])
    x = await_state(a,url,"paused")
    assert len(x["steps"])==2
    x = action(url,x,"stop",step=2,message="独立中断")
    assert [s["state"] for s in x["steps"]]==["waiting","blocked"]
    action(url,x,"resume")
    x = await_state(a,url,"blocked")
    assert x["steps"][0]["state"]=="accepted" and not x["steps"][1].get("jobId")
    old = x["steps"][0]["jobId"]
    action(url,x,"retry",step=2,message="恢复第二项")
    x = await_state(a,url,"completed")
    assert x["steps"][0]["jobId"]==old and len(a.call(url)["answers"])==2
    linked = f"/ai/agents/{who['id']}/activity?threadId={seed['threadId']}"
    assert any(i["id"]==x["id"] and i["parentRunId"]==seed["id"] for i in a.call(linked))
    other.call(linked,want=404)
    assert any(i["id"]==x["id"] for i in a.call(f"/ai/agents/{emps['librarian']['id']}/activity"))
    other.call(p+"/overview",want=403)
    row = next(i for i in a.call(p+"/overview")["items"] if i["id"]==x["id"])
    assert row["done"]==2 and not set(row)&{"goal","title","steps","issue","journal","answers"}
    passed("会话来源和归属、计划/员工视图编号、单步中断与恢复、受限空间看板")
    g = "/ai/goals"
    payload = dict(**base, inspect=True, tasks=jobs[:1], checks=[dict(kind="json",slot="metrics",fields=["spend"])])
    b = a.call(g,payload)
    url = g+"/"+str(b["id"])
    b = await_state(a,url,"inspect")
    path = url+"/artifacts"
    read = path+"?step=1"
    other.call(read,want=404)
    original = a.call(read)
    assert original["items"][0]["id"]==original["selected"]
    assert original["items"][0]["origin"]=="employee" and json.loads(original["items"][0]["body"])["spend"]>0
    def edit(row,operation,want=200,**kw):
        return a.call(path,dict(step=1, revision=row["revision"], action=operation, **kw),want=want)
    for bad in ('{"x":1,"x":2}',"null","[]",'{"x":"'+'x'*33000+'"}'):
        edit(b,"publish",400,body=bad)
    edit(b,"bind",404,version=94)
    c = edit(b,"publish",body='{"wrong":true}')
    assert c["version"]==2 and a.call(read)["selected"]==original["selected"]
    edit(b,"bind",409,version=2)
    c = edit(c["board"],"bind",version=2)["board"]
    assert c["steps"][0]["state"]=="blocked" and c["steps"][0]["issue"]
    action(url,c,"finish",409,step=1)
    c = edit(c,"publish",body='{"spend":123.50}')["board"]
    c = edit(c,"bind",version=3)["board"]
    assert c["state"]=="inspect"
    assert a.call(read)["items"][0]["origin"]=="owner"
    c = edit(c,"bind",version=1)["board"]
    assert a.call(read)["selected"]==original["selected"]
    action(url,c,"finish",step=1)
    c = await_state(a,url,"completed")
    edit(c,"bind",409,version=3)
    assert len(a.call(read)["items"])==3 and a.call(url+"/attempts")[0]["artifactId"]==original["selected"]
    passed("JSON 原始产物、不可变历史、多版本发布、失效字段阻断、绑定复验与用户完成确认")


if __name__ == "__main__":
    run()
