"""Synthetic employee teams and checkpoint tests on the disposable fixture."""
from concurrent.futures import ThreadPoolExecutor
import secrets

from acceptance import Client, STAMP, live, passed, wait
from qa_flows import prepare, db
from qa_ai import definition

def await_state(client, url, *states):
    def poll():
        b = client.call(url+"?summary=1")["board"]
        if b["state"] in states:
            return b
        assert b["state"] in ("working","paused"), (b["state"], [(x["state"],x.get("issue")) for x in b["steps"]])
    return wait(poll,limit=42)

def run():
    a = Client().login()
    Client().login("chen").call("/ai/teams",want=403)
    source = live(a)["id"]
    codes=["ai:team:view","ai:team:run","ai:agent:view","ai:agent:run","ai:run:view","ai:run:cancel","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"]
    user,revoke = prepare(a,"tmember",codes,"department")
    local = next(x["id"] for x in a.call("/ai/models")["items"] if x["code"]=="local")
    skills = {x["code"]:x["id"] for x in a.call("/ai/skills")}
    def bot(name,skill,**args):
        return a.call("/ai/agents",definition(name,modelId=local,skillId=skills[skill],**args))
    data = bot("tdata","metrics")
    doc = bot("tdoc","lookup")
    check = bot("tcheck","lookup",requiresReview=True)
    cfg={"name":"经营复核组"+STAMP,"leadId":data["id"],"enabled":True,
        "members":[{"agentId":v["id"],"skillId":v["skillId"],"duty":w} for v,w in [(data,"查询经营指标"),(doc,"解释定义"),(check,"复核文档")]]}
    user.call("/ai/teams",{"config":cfg},want=403)
    t=a.call("/ai/teams",{"config":cfg})
    path=f"/ai/teams/{t['id']}"
    assert any(v["id"]==t["id"] and v["canRun"] and not v["canManage"] for v in user.call("/ai/teams"))
    a.call("/ai/teams",{"config":{**cfg,"name":cfg["name"]+"二"}},want=409)
    a.call(f"/ai/agents/{doc['id']}",{"revision":doc["revision"]},"DELETE",400)
    payload={"revision":t["revision"],"goal":f"昨天投放消耗；@{doc['name']} ROI如何计算","sourceId":source,"inspect":True,"criteria":"保留口径","limits":"只查本部门","key":secrets.token_hex(16)}
    route=user.call(path+"/plan",payload)
    assert [v["agentId"] for v in route]==[data["id"],doc["id"]],route
    user.call(path+"/plan",{**payload,"share":True},want=403)
    user.call(path+"/plan",{**payload,"goal":"@missing test"},want=400)
    user.call(path+"/plan",{**payload,"tasks":[{**route[0],"needs":[1]}]},want=400)
    route[1]["needs"]=[1]
    payload["tasks"]=route
    with ThreadPoolExecutor(3) as pool:
        jobs=list(pool.map(lambda _:user.call(path+"/start",payload),range(3)))
    assert len({v["id"] for v in jobs})==1
    user.call(path+"/start",{**payload,"goal":"替换指令"},want=409)
    url=f"/ai/team-runs/{jobs[0]['id']}"
    a.call(url,want=404)
    a.call(path,{"revision":1},"DELETE",409)
    a.call(path,{"revision":1,"config":cfg},"PUT",409)
    b=await_state(user,url,"inspect")
    assert [x["state"] for x in b["steps"]]==["inspect","waiting"]
    first=b["steps"][0]["jobId"]
    user.call(f"/ai/runs/{first}",want=404)
    res=user.call(url)["answers"]["1"]["result"]
    assert "华东" in res["scope"],res["scope"]
    assert b["criteria"]=="保留口径" and b["limits"]=="只查本部门"
    def act(b,action,**data):
        return user.call(url+"/action",{"action":action,"revision":b["revision"],**data})
    user.call(url+"/action",{"action":"accept","step":2,"revision":b["revision"]},want=409)
    b=act(b,"pause")
    b=act(b,"accept",step=1)
    assert b["state"]=="paused" and not b["steps"][1].get("jobId")
    b=act(b,"reassign",step=2,message="改由独立员工核对",agentId=check["id"])
    act(b,"resume")
    def pending():
        y=user.call(url+"?summary=1")["board"]["steps"][1]
        return y.get("jobId") if y["state"]=="pending" else None
    pid=wait(pending)
    a.call(f"/ai/reviews/{pid}",{"decision":"reject","reason":"重新确认"})
    b=await_state(user,url,"blocked")
    act(b,"retry",step=2,message="核对后再次提交")
    second=wait(pending)
    assert pid!=second
    a.call(f"/ai/reviews/{second}",{"decision":"approve"})
    b=await_state(user,url,"inspect")
    act(b,"accept",step=2)
    b=await_state(user,url,"completed")
    assert b["steps"][1]["past"]==[pid] and b["steps"][0]["jobId"]==first
    assert len(user.call(url)["answers"])==2
    a.call(url+"/member?step=2",want=404)
    history=user.call(url+"/member?step=2")["attempts"]
    assert [x["id"] for x in history]==[pid,second]
    assert history[0]["state"]=="rejected" and history[1]["answer"] and history[1]["reviewedAt"]
    assert "answer" not in history[0]
    passed("编制排他、权限、点名、拆解、并发去重、暂停、依赖、改派、驳回重试、双人审批和分部门结果")
    act(b,"follow",message="@"+doc["name"]+" 投放")
    b=await_state(user,url,"inspect")
    assert len(b["steps"])==3 and b["goal"]==payload["goal"]
    act(b,"accept",step=3)
    b=await_state(user,url,"completed")
    a.call(path,{"revision":1},"DELETE")
    user.call(path+"/start",{**payload,"key":secrets.token_hex(16)},want=404)
    assert len(user.call(url)["answers"])==3
    revoke()
    user.call(url,want=404)
    passed("多轮团队讨论、历史保留、解散后禁用和实时撤权")

if __name__=="__main__":
    run()
