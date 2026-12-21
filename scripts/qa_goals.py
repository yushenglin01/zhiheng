"""Persistent goals on the disposable 8714 fixture. No live application restart."""
from acceptance import Client, MODE, STAMP, live, passed, wait
from qa_flows import db, prepare
from qa import dc, wait_ready
import secrets

def run():
    a=Client().login()
    codes=["ai:goal:view","ai:goal:run","ai:agent:view","ai:agent:run","ai:run:view","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"]
    c,revoke=prepare(a,"objective",codes,"department")
    agents=c.call("/ai/agents")["items"]
    sid=live(a)["id"]
    def order(code,q,**other):
        m=next(x for x in agents if x["code"]==code)
        return {"agentId":m["id"],"skillId":m["skillId"],"title":m["name"],"question":q,**other}
    root="/ai/goals"
    data=order("analyst","昨天投放消耗",sourceId=sid)
    doc=order("librarian","{{input}}")
    check={"kind":"json","slot":"metrics","fields":["spend"]}
    template={"title":"阶段验收"+STAMP,"goal":"生成可核对的经营数据","tasks":[data,doc],"budget":{"turns":1,"cooldown":2},"checks":[check,{"kind":"manual"}],"key":secrets.token_hex(16)}
    c.call(root,{**template,"checks":[check,check]},want=400)
    c.call(root,{**template,"share":True},want=403)
    b=c.call(root,template)
    assert c.call(root,template)["id"]==b["id"]
    c.call(root,{**template,"title":"替换"},want=409)
    url=root+"/"+str(b["id"])
    a.call(url,want=404)
    def until(url,state):
        def get():
            row=c.call(url+"?summary=1")["board"]
            if row["state"]==state:return row
            assert row["state"] in ("working","cooldown"),(row["state"],row.get("issue"),[s.get("issue") for s in row["steps"]])
        return wait(get,limit=38)
    def act(b,action,want=200,**data):
        return c.call(root+"/"+str(b["id"])+"/action",{"revision":b["revision"],"action":action,**data},want=want)
    b=until(url,"needs_input")
    initial=b["steps"][0]["jobId"]
    assert c.call(url+"/attempts")[0]["slot"]=="metrics"
    assert len(c.call(url)["answers"])==1
    dc(MODE,"stop","--timeout","20","app")
    try:
        assert db(f"select state from ai_boards where id={b['id']}")=="needs_input"
    finally:
        dc(MODE,"start","app")
        wait_ready(MODE)
    b=until(url,"needs_input")
    assert b["steps"][0]["jobId"]==initial
    act(b,"input",step=2,message="投放")
    act(b,"input",409,step=2,message="替换")
    b=until(url,"paused")
    assert b["policy"]["used"]==1 and "预算" in b["issue"]
    b=act(b,"budget",budget={"turns":2,"calls":2,"repairs":1})
    act(b,"resume")
    b=until(url,"inspect")
    assert b["policy"]["inputs"][0]["consumedBy"]==b["steps"][1]["jobId"]
    act(b,"accept",step=2)
    b=until(url,"completed")
    assert len(c.call(url)["answers"])==2 and b["steps"][0]["jobId"]==initial
    assert [x["state"] for x in c.call(url+"/attempts")]==["accepted","accepted"]
    act(b,"resume",409)
    passed("JSON 指标验收、补充输入、断点重启、轮次预算暂停、恢复、逐项证据及终态保护")
    bad={**template,"tasks":[data],"checks":[{**check,"fields":["missing"]}],"key":secrets.token_hex(16),"budget":{}}
    x=c.call(root,bad)
    u=root+"/"+str(x["id"])
    x=until(u,"blocked")
    assert "missing" in x["steps"][0]["issue"]
    x=act(x,"amend",step=1,check=check)
    act(x,"retry",step=1,message="按已有指标重新核实")
    x=until(u,"completed")
    assert [v["checkRevision"] for v in c.call(u+"/attempts")]==[2,1]
    x=c.call(root,{**bad,"tasks":[doc],"key":secrets.token_hex(16)})
    y=root+"/"+str(x["id"])
    x=until(y,"needs_input")
    x=act(x,"cancel")
    assert x["state"]=="cancelled"
    act(x,"input",409,step=1,message="投放")
    slot=order("analyst","{{input}}",sourceId=sid)
    more=c.call(root,{**template,"key":secrets.token_hex(15),"budget":{"turns":3,"cooldown":3},"tasks":[data,slot,slot],"checks":[check,{"kind":"answer"},{"kind":"answer"}]})
    stream=root+"/"+str(more["id"])
    batch={"key":secrets.token_hex(16),"items":["昨天投放消耗","本月投放消耗"]}
    a.call(stream+"/inputs",batch,want=404)
    c.call(stream+"/inputs",{**batch,"items":batch["items"]*2},want=400)
    assert len(c.call(stream+"/inputs",batch)["policy"]["inputs"])==2
    c.call(stream+"/inputs",{**batch,"items":["替换内容"]},want=409)
    def midway():
        row=c.call(stream+"?summary=1")["board"]
        assert row["state"] in ("cooldown","working"),row["state"]
        return row if row["state"]=="cooldown" and row["policy"]["used"]==2 else None
    mid=wait(midway,limit=35)
    before=mid["policy"]["inputs"][0]["consumedBy"]
    assert "consumedBy" not in mid["policy"]["inputs"][1]
    dc(MODE,"stop","--timeout","20","app")
    try:
        assert db(f"select count(*) from ai_goal_attempts where board_id={more['id']}")=="2"
    finally:
        dc(MODE,"start","app")
        wait_ready(MODE)
    again=c.call(stream+"/inputs",batch)
    assert len(again["policy"]["inputs"])==2
    final=until(stream,"completed")
    assert len(c.call(stream+"/attempts"))==3
    refs=[x["consumedBy"] for x in final["policy"]["inputs"]]
    assert refs==[before,final["steps"][2]["jobId"]] and refs[1]>before
    assert [x["text"] for x in final["policy"]["inputs"]]==batch["items"]
    c.call(stream+"/inputs",{**batch,"key":secrets.token_hex(16)},want=409)
    passed("多条补充入队，中途重启继续，幂等重放、跨账号隔离和逐条消费")
    revoke()
    c.call(url,want=404)
    passed("缺字段阻断、要求修订、按新代次重试、取消与实时撤权")
if __name__=="__main__":
    run()
