"""Exercises queue, cron, event rules and a workflow loop on the isolated QA stack."""
from concurrent.futures import ThreadPoolExecutor
import secrets
from acceptance import Client, STAMP, live, wait, passed
from qa_ai import definition,finish
from qa_flows import prepare, save, start, db

def run():
    a=Client().login()
    codes=["ai:trigger:view","ai:trigger:run","ai:trigger:hook","ai:trigger:emit","ai:agent:view","ai:agent:run","ai:run:view","knowledge:document:view","knowledge:document:search","ai:flow:view","ai:flow:edit","ai:flow:publish","ai:flow:run","ai:flow:hook","bi:query:execute","bi:ask:execute"]
    user,revoke=prepare(a,"signal",codes,"department")
    base="/ai/triggers"
    Client().login("chen").call(base,want=403)
    roster=user.call("/ai/agents")["items"]
    data=next(v for v in roster if v["code"]=="analyst")
    doc=next(v for v in roster if v["code"]=="librarian")
    target={"target":"agent","targetId":doc["id"],"skillId":doc["skillId"],"question":"ROI"}
    def create(pattern,task=target,want=200,**filters):
        return user.call(base,{"pattern":pattern,"name":pattern+STAMP,"enabled":True,"spec":{**task,"filter":{"rate":10,"cooldown":0,**filters}}},want=want)
    def path(t):return base+"/"+str(t["id"])
    def history(t,state="sent"):
        def poll():
            events=user.call(path(t)+"/events")
            for e in events:
                if e["state"]==state:
                    assert not {"body","eventKey","digest","chain"}.intersection(e)
                    return e
            assert not [v for v in events if v["state"]=="failed"],events
        return wait(poll,limit=34)
    cron={"expression":"*/2 * * * * *","zone":"Asia/Shanghai"}
    create("typo",want=400)
    create("cron",want=400,zone="Etc/Unknown",expression="* * * * *")
    create("webhook",{**target,"question":"{{untrusted}}"},400)
    assert len(user.call(base+"/preview",{"pattern":"cron","filter":{"rate":5,**cron}})["times"])==5
    one=create("cron",expression="0 1 1 1 *",zone="Asia/Shanghai")
    body={"revision":one["revision"],"key":secrets.token_hex(14)}
    now=path(one)+"/run"
    a.call(now,body,want=404)
    user.call(now,{**body,"revision":0},want=409)
    result=user.call(now,body)
    assert user.call(now,body)==result and history(one)["id"]==result["id"]
    assert next(p for p in user.call("/ai/schedules")["plans"] if p["kind"]=="cron" and p["id"]==one["id"])["nextAt"]==one["nextAt"]
    user.call(path(one)+"/enable",{"revision":1,"enabled":False})
    user.call(now,{**body,"revision":2},want=409)
    passed("计划立即运行、相同请求去重、下次时间不变与停用拒绝")
    t=create("cron",**cron,cooldown=120)
    try:
        hit=history(t)
        assert history(t,"cooldown")
        finish(user,{"id":hit["resultId"]})
    finally:
        user.call(path(t)+"/enable",{"revision":1,"enabled":False})
    passed("Cron 五次预览、定时执行和冷却")
    webhook=create("webhook",{"target":"agent","targetId":data["id"],"sourceId":live(a)["id"],"skillId":data["skillId"],"question":"{{content}}"},rate=1)
    url=path(webhook)
    a.call(url+"/events",want=404)
    token=user.call(url+"/token",{"revision":1})["token"]
    assert token not in str(user.call(base))
    msg={"eventId":secrets.token_hex(12),"topic":"sales.approved","content":"昨天投放消耗"}
    def hook(want=200,**delta):
        return Client().call("/events/"+str(webhook["id"]),{**msg,**delta},headers={"Authorization":"Bearer "+token},want=want)
    hook(400,userId=a.user["id"])
    hook(400,topic="workflow_completion")
    with ThreadPoolExecutor(4) as pool:
        assert len(set(pool.map(lambda _:hook()["id"],range(4))))==1
    hook(409,content="修改请求")
    hit=history(webhook)
    hook(eventId="another")
    history(webhook,"limited")
    assert "华东" in finish(user,{"id":hit["resultId"]})["answer"]["result"]["scope"]
    assert "{{content}}" not in str(user.call(url+"/events"))
    user.call(url+"/token",{"revision":2,"revoke":True})
    hook(403)
    user.call(url,{"revision":3},"DELETE")
    passed("事件签发与撤销、并发重投、冲突、限速、无权访问、事件注入拦截与结果隔离")
    content=create("content_match",{**target,"question":"{{content}}"},contains="roi")
    channel=create("channel_message",channel="feishu",sender="ops")
    incoming={"eventId":"msg01","topic":"channel_message","sender":"ops","channel":"feishu","content":"ROI"}
    for changes,n in [({"bot":True},0),({"sender":"wrong","eventId":"msg02"},1),({},2)]:
        assert len(user.call("/ai/events",{**incoming,**changes})["receipts"])==n
    assert history(channel) and history(content)
    lifecycle=create("agent_lifecycle",phase="spawned")
    a.call("/ai/agents",definition("evt",modelId=doc["modelId"],skillId=doc["skillId"]))
    assert history(lifecycle)["origin"]=="employee"
    passed("渠道、发送者、机器人过滤、员工生命周期与大小写内容匹配")
    spec={"name":"事件回环验证"+STAMP,"nodes":[{"key":"doc","name":"查找依据","kind":"agent","needs":[],"agentId":doc["id"],"skillId":doc["skillId"],"question":"ROI"}]}
    f,_=save(user,spec)
    loop=create("workflow_completion",{"target":"flow","targetId":f["id"],"version":f["version"]},phase="succeeded",refId=f["id"])
    start(user,f)
    sent=history(loop)
    assert history(loop,"loop")
    assert len(user.call(path(loop)+"/events"))==2
    x=user.call("/ai/flow-runs/"+str(sent["resultId"]))
    assert x["run"]["trigger"]=="event" and x["run"]["state"]=="succeeded"
    revoke()
    assert not user.call("/ai/teams",want=403).get("items")
    passed("流程结束事件、自动重启一次及循环链路拦截")
if __name__=="__main__":
    run()
