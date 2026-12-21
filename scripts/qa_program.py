"""Synthetic parameterized workflows. The imported helper enforces the local test project."""
from acceptance import Client, STAMP, live, passed
from qa_flows import prepare, save, runpath, finish
import json
import secrets

def run():
    a=Client().login()
    codes=["ai:flow:view","ai:flow:edit","ai:flow:publish","ai:flow:run","ai:flow:export","ai:flow:review","ai:agent:memory","ai:agent:view","ai:agent:run","ai:run:view","ai:run:cancel","bi:query:execute","bi:ask:execute","bi:query:export","knowledge:document:view","knowledge:document:search"]
    user,revoke=prepare(a,"batch",codes,"department")
    roster=user.call("/ai/agents")["items"]
    analyst=next(x for x in roster if x["code"]=="analyst")
    doc=next(x for x in roster if x["code"]=="librarian")
    x={"key":"data","name":"经营数据","kind":"agent","needs":[],"agentId":analyst["id"],"skillId":analyst["skillId"],"sourceId":live(a)["id"],"question":"{{inputs.period}}投放消耗"}
    c={"key":"judge","kind":"condition","name":"阈值判断","needs":["data"],"expression":"outputs.data.total.spend > inputs.minimum && inputs.enabled"}
    y={"key":"search","name":"检索","kind":"agent","needs":["judge"],"branch":"yes","agentId":doc["id"],"skillId":doc["skillId"],"each":["ROI","投放"],"serial":True,"question":"{{item}}"}
    z={"key":"negative","name":"未满足","kind":"compose","needs":["judge"],"branch":"no","template":"未达目标"}
    delay={"key":"pause","name":"等待","kind":"delay","delay":1,"needs":["search","negative","data"]}
    report={"key":"summary","name":"输出","kind":"compose","template":'{"amount":{{outputs.data.total.spend}},"period":{{inputs.period|toJson}},"extra":{{outputs.negative.text|toJson}}}',"json":True,"needs":["data","pause","negative"]}
    approve={"key":"approval","name":"批准后写入","kind":"approval","needs":["summary"]}
    journal={"key":"entry","kind":"write_memory","name":"项目记录","agentId":doc["id"],"strategy":"upsert_kv","section":"财务","needs":["approval"]}
    params=[{"key":"period","name":"周期","type":"choice","choices":["昨天","最近七天"],"default":"昨天"},{"key":"minimum","name":"阈值","type":"number","default":"0"},{"key":"enabled","name":"开关","type":"bool","default":"true"}]
    draft={"name":"自动复核"+STAMP,"inputs":params,"nodes":[x,c,y,z,delay,report,approve,journal]}
    for bad in [{**x,"question":"{{inputs.unknown}}"}, {**x,"question":"{{outputs.data.text}}"}]:
        user.call("/ai/flows",{"draft":{**draft,"nodes":[bad]}},want=400)
    v,path=save(user,draft)
    def invoke(values,key=None,want=200):
        return user.call(path+"/run",{"key":key or secrets.token_hex(16),"version":1,"inputs":values},want=want)
    for p in [{"period":"任意"},{"minimum":"NaN"},{"undeclared":"x"}]:
        invoke(p,want=400)
    journal_url=f"/ai/agents/{doc['id']}/journal"
    for i in range(2):
        enabled="false" if i else "true"
        values={"period":"昨天","enabled":enabled}
        key=secrets.token_hex(12)
        job=invoke(values,key)
        assert invoke(values,key)["id"]==job["id"]
        invoke({**values,"period":"最近七天"},key,want=409)
        finish(user,job,"review")
        url=runpath(job)
        scope=a.call(url+"?review=1")
        assert not scope.get("results") and not scope.get("generated")
        if i==0:
            assert not user.call(journal_url)
        assert "generated" in user.call(url)
        user.call(url+"/review",{"decision":"approve","reason":"自审"},want=403)
        a.call(url+"/review",{"decision":"approve","reason":"已核对执行范围"})
        finish(user,job)
        detail=user.call(url)
        assert detail["run"]["progress"]["search"]["state"]==("skipped" if i else "succeeded")
        result=json.loads(detail["generated"]["entry"])
        assert result["amount"]==detail["results"]["data"]["answer"]["result"]["total"]["spend"]
        assert result["extra"]==("未达目标" if i else "")
        if not i:assert detail["results"]["search__1"]["question"]=="ROI"
        rows=user.call(journal_url)
        assert len(rows)==1 and rows[0]["runId"]==job["id"]
        assert not a.call(journal_url)
        assert user.call(url+"/export?format=docx",raw=True).startswith(b"PK")
    passed("类型与幂等、串行展开、表达式双分支、定时等待、JSON 组合、审批后工作记录及隔离")
    user.call("/ai/journal/"+str(rows[0]["id"]),{},"DELETE")
    assert not user.call(journal_url)
    revoke()
    user.call(url,want=(401,403,404))
    passed("个人工作记录移除、员工授权失效后禁止读取旧组合结果")

if __name__=="__main__":
    run()
