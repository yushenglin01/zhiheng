"""Real planning jobs on the disposable 8714 PostgreSQL/Rill project."""
from acceptance import Client, STAMP, live, passed, wait
from qa_flows import db, prepare
import secrets


def run():
    admin=Client().login()
    codes=["ai:plan:view","ai:plan:run","ai:agent:view","ai:agent:run","ai:run:view","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"]
    user,revoke=prepare(admin,"planning",codes,"department")
    staff=user.call("/ai/agents")["items"]
    root="/ai/plans"
    assert user.call(root+"/runtimes")==[{"model":False,"name":"local"}]
    def task(code,text,source=None):
        e=next(x for x in staff if x["code"]==code)
        return {"title":e["name"],"agentId":e["id"],"skillId":e["skillId"],"question":text,"sourceId":source}
    sid=live(admin)["id"]
    first={"task":task("librarian","找不到的条目"+STAMP),"required":True}
    second={"task":task("analyst","昨天投放消耗",sid),"fallback":True}
    unused={"task":task("librarian","归档"),"keywords":["归档"]}
    req={"title":"规划"+STAMP,"goal":"检查投放口径","options":[first,second,unused],"runtime":"local","mode":"react","review":True,"maxActions":2,"key":secrets.token_hex(12)}
    user.call(root,{**req,"runtime":"model"},want=400)
    user.call(root,{**req,"options":[first,first]},want=400)
    user.call(root,{**req,"maxActions":7},want=400)
    user.call(root,{**req,"options":[second,second]},want=400)
    user.call(root,{**req,"share":True,"lead":{"agentId":1,"skillId":1}},want=403)
    b=user.call(root,req)
    assert user.call(root,req)["id"]==b["id"]
    user.call(root,{**req,"mode":"plan"},want=409)
    url=f"{root}/{b['id']}"
    admin.call(url,want=404)
    def get(path,state):
        def fetch():
            x=user.call(path+"?summary=1")["board"]
            if x["state"]==state:return x
            assert x["state"]=="working",(x["state"],x.get("issue"),[v.get("issue") for v in x["steps"]])
        return wait(fetch,limit=40)
    def act(x,action,want=200,**other):
        return user.call(root+"/"+str(x["id"])+"/action",{"revision":x["revision"],"action":action,**other},want=want)
    x=get(url,"paused")
    assert len(x["steps"])==1 and x["steps"][0]["option"]==1
    assert db(f"select count(*) from ai_runs where board_id={x['id']}")=="0"
    act(x,"runtime",400,runtime="model")
    act(x,"resume")
    act(x,"resume",409)
    y=get(url,"paused")
    assert y["planning"]["round"]==2 and y["steps"][-1]["option"]==2 and y["steps"][0]["state"]=="accepted"
    act(y,"resume")
    z=get(url,"completed")
    assert len(z["steps"])==2 and z["steps"][0]["jobId"]==y["steps"][0]["jobId"]
    assert user.call(url)["answers"]["2"]["result"]["total"]["spend"]>0
    assert db(f"select count(*) from ai_runs where board_id={x['id']}")=="2"
    act(z,"resume",409)
    passed("逐轮选择、实际空检索触发备用动作、事前确认、Rill 取数、预算与重复请求保护")
    req.update(mode="plan",review=False,inspect=True,key=secrets.token_hex(12),options=[first,{**second,"fallback":False,"keywords":["投放"]},unused])
    b=user.call(root,req)
    url=f"{root}/{b['id']}"
    x=get(url,"inspect")
    assert [s["option"] for s in x["steps"]]==[1,2] and x["planning"]["round"]==1
    assert all(s["state"]=="inspect" for s in x["steps"])
    x=act(x,"accept",step=1)
    x=get(url,"inspect")
    x=act(x,"accept",step=2)
    get(url,"completed")
    assert len(user.call(url)["answers"])==2
    passed("先计划后派工，独立任务在同一轮执行，逐项验收与任务结果回看")
    primary={"task":task("analyst","昨天投放消耗按渠道汇总",sid),"required":True,"groups":["c3","day"]}
    rule={**req,"review":False,"inspect":False,"options":[primary],"key":secrets.token_hex(12),"mode":"react","maxActions":2}
    user.call(root,{**rule,"options":[{**primary,"groups":["c1"]}]},want=403)
    assert db(f"select count(*) from ai_boards where public_key='{rule['key']}'")=="0"
    run=user.call(root,rule)
    dynamic=f"{root}/{run['id']}"
    final=get(dynamic,"completed")
    assert len(final["steps"])==2 and final["steps"][1]["drill"]["group"]=="c3"
    r=user.call(dynamic)["answers"]
    base=r["1"]["result"]
    chosen=max(base["rows"][:10],key=lambda x:x["spend"])
    drill=r["2"]["result"]
    assert drill["plan"]=={**base["plan"],"group":"c3","filterBy":"c2","filterValue":chosen["c2"]}
    assert abs(drill["total"]["spend"]-chosen["spend"])<0.02
    assert any(v["kind"]=="drill" for v in final["journal"])
    passed("按渠道结果动态选择最高消耗行，授权分组再查询并比对总额，拒绝隐藏分组，保留决策依据")
    req.update(review=True,inspect=False,key=secrets.token_hex(12))
    x=user.call(root,req)
    url=f"{root}/{x['id']}"
    x=get(url,"paused")
    revoke()
    user.call(url,want=404)
    assert not user.call(root)
    assert db(f"select count(*) from ai_runs where board_id={x['id']}")=="0"
    passed("收回员工范围后旧计划与待派发任务不可见，未生成任务记录")


if __name__=="__main__":
    run()
