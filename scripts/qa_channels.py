"""Signed, private callbacks for the isolated production-mode fixture only."""
import base64
import hashlib
import hmac
import json
import secrets
import time
from concurrent.futures import ThreadPoolExecutor
from acceptance import approx, wait, passed

def config(key,issuer):
    def secret(label):
        return "whsec_"+base64.b64encode(hashlib.sha256((key+label).encode()).digest()).decode()
    return {net:{"network":net,"appId":"bot-"+net,"name":net,"tenant":"corp","endpoint":issuer+"/im/"+net,
                 "incomingKey":secret(net+"in"),"outgoingKey":secret(net+"out"),"rooms":["approvedRoom"] if net=="wecom" else [],"allowAnswers":net!="dingtalk"}
            for net in ("wecom","feishu","dingtalk")}

def incoming(net,text,event,remote,group):
    app="bot-"+net
    if net=="wecom":
        return {"cmd":"aibot_msg_callback","body":{"msgid":event,"aibotid":app,
            "chattype":"group" if group else "single","from":{"userid":remote},"msgtype":"text","text":{"content":text}}}
    if net=="dingtalk":
        return {"msgId":event,"robotCode":app,"senderStaffId":remote,"senderCorpId":"corp","chatbotCorpId":"corp",
            "conversationType":"2" if group else "1","msgtype":"text","text":{"content":text}}
    return {"schema":"2.0","header":{"event_type":"im.message.receive_v1","app_id":app,"tenant_key":"corp"},
        "event":{"sender":{"sender_id":{"open_id":remote},"sender_type":"user","tenant_key":"corp"},
        "message":{"message_id":event,"chat_type":"group" if group else "p2p","message_type":"text","content":json.dumps({"text":text})}}}

def verify(admin,sid,Client,key,db):
    base="/ai/channels"
    codes=["ai:channel:view","ai:channel:link","ai:channel:reply","ai:channel:signal","ai:agent:view","ai:agent:run",
        "ai:run:view","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search",
        "ai:flow:view","ai:flow:edit","ai:flow:publish","ai:flow:run","ai:flow:receive","ai:flow:send","ai:flow:review",
        "ai:channel:group","ai:channel:report","ai:channel:review","ai:trigger:view","ai:trigger:run","ai:trigger:emit"]
    role=admin.call("/system/roles",{"code":"relaytest","name":"渠道接入","active":True,
        "grant":{"scope":"department","clearance":"member","codes":codes}})
    initial,password=secrets.token_hex(17),secrets.token_hex(18)
    account={"login":"relay.only","name":"消息验收","department":"华东运营","active":True,"roleIds":[role["id"]]}
    admin.call("/users",{**account,"password":initial})
    user=Client().login(account["login"],initial)
    user.call("/password",{"old":initial,"new":password})
    user.login(account["login"],password)
    assert len(user.call(base)["targets"])==3 and not user.call(base)["links"]
    agents=user.call(base+"/options")["items"]
    worker=next(x for x in agents if x["code"]=="analyst")
    doc=next(x for x in agents if x["code"]=="librarian")
    trigger=user.call("/ai/triggers",{"pattern":"channel_message","name":"私聊派发","enabled":True,
        "spec":{"target":"agent","targetId":doc["id"],"skillId":doc["skillId"],"question":"哪一天计入？",
                "filter":{"rate":10,"cooldown":0,"sender":"staff01","channel":"feishu"}}})
    def send(text,want=200,event=None,remote="staff01",group=False,offset=0,tamper=False,room=None):
        payload=incoming(net,text,event or secrets.token_hex(12),remote,group)
        if room:payload["body"]["chatid"]=room
        post(payload,"incoming",want,offset,tamper)
    def post(payload,endpoint,want,offset,tamper):
        webhook_id=f"im-0-{net}-"+secrets.token_hex(16)
        stamp=str(int(time.time())+offset)
        raw=json.dumps(payload,ensure_ascii=False).encode()
        signature=hmac.new(hashlib.sha256((key+net+"in").encode()).digest(),
            webhook_id.encode()+b'.'+stamp.encode()+b'.'+raw,hashlib.sha256).digest()
        headers={"Webhook-Id":webhook_id,"Webhook-Timestamp":stamp,"Origin":"",
            "Webhook-Signature":"v1,"+base64.b64encode(signature).decode()}
        if tamper:payload["altered"]=True
        reply=Client().call("/channels/"+endpoint+"/"+net,payload,want=want,headers=headers)
        if want==200:assert reply=={"ok":True}
    for net in ["wecom","feishu","dingtalk"]:
        opts={"alias":net,"agentId":worker["id"],"skillId":worker["skillId"],"sourceId":sid,"answer":net!="dingtalk","signals":net=="feishu"}
        if net=="wecom":opts.update(follow=True,groupsEnabled=True,reports=True)
        if net=="dingtalk":user.call(base+"/pair",{**opts,"answer":True},want=403)
        first=user.call(base+"/pair",opts)
        pair=user.call(base+"/pair",opts)
        path=base+"/"+str(pair["link"]["id"])
        admin.call(path+"/history",want=404)
        admin.call(path,method="DELETE",want=404)
        token=pair["code"]
        send(first["code"],403)
        send(token,403,group=True)
        send(token,403,tamper=True)
        send(token,403,offset=-330)
        send(token)
        send(token,403,remote="staff02")
        send("未绑定",403,remote="staff02")
        listed=user.call(base)
        assert listed["links"][0]["status"]=="linked" and not any(v in str(listed) for v in (token,"staff01","whsec_","fixture:"))
        event=secrets.token_hex(12)
        with ThreadPoolExecutor(3) as workers:
            list(workers.map(lambda i:send("2026-06-01至2026-06-03各城市收入",event=event),range(3)))
        send("不同的内容",409,event=event)
        def check():
            v=user.call(path+"/history")
            assert len(v)==2 and "runId" in v[0] and "runId" not in v[1] and "staff01" not in str(v)
            assert not [h for h in v if h["state"]=="blocked" or h["state"]=="failed" and net!="feishu"],v
            if net=="feishu" and v[0]["state"]=="failed" and v[0]["attempts"]==1:
                assert v[0]["httpCode"]==400
                user.call(base+"/messages/"+str(v[0]["id"])+"/retry",{})
                return
            if all(h["state"]=="delivered" for h in v):return v[0]
        message=wait(check,limit=28)
        assert message["attempts"]==(1 if net=="dingtalk" else 2)
        detail=user.call("/ai/runs/"+str(message["runId"]))
        approx(detail["answer"]["result"]["total"]["sales"],5400.5)
        if net=="wecom":
            q="2026-06-01至2026-06-03各城市收入"
            def delivered(client,url,predicate):
                def ready():
                    rows=[r for r in client.call(url+"/history") if predicate(r)]
                    if not rows:return
                    assert len(rows)==1 and rows[0]["state"] not in ("blocked","failed"),rows
                    assert all(v not in str(rows) for v in ("ticket","staff0","approvedRoom"))
                    if rows[0]["state"]=="delivered":return rows[0]
                return wait(ready,limit=25)
            def ask(client,url,sender,previous,room=False,text=q):
                last=client.call(url+"/history")[0]["id"]
                send(text,remote=sender,group=room,room="approvedRoom" if room else "")
                record=delivered(client,url,lambda r:r["id"]>last and "runId" in r)
                d=client.call("/ai/runs/"+str(record["runId"]))
                assert d["run"].get("previousId")==previous and d["run"]["state"]=="succeeded"
                return record["runId"]
            send(q,403,group=True,room="unknownRoom")
            group=ask(user,path,"staff01",None,True)
            ask(user,path,"staff01",message["runId"],False,"按城市呢")
            def bind(client,remote,**opts2):
                code=client.call(base+"/pair",{**opts,**opts2})
                send(code["code"],remote=remote)
                url=base+"/"+str(code["link"]["id"])
                delivered(client,url,lambda r:True)
                return url
            ap=bind(admin,"staff02",answer=False,reviews=True,reports=False)
            ask(admin,ap,"staff02",None,True)
            ask(user,path,"staff01",group,True,"按城市呢")
            send("/new")
            delivered(user,path,lambda r:r["topic"]=="reset" if r.get("topic") else False)
            ask(user,path,"staff01",None)
            passed("跨账户群聊上下文隔离、沿用本人条件、仅私聊送达、重置和非白名单拒绝")
            peer={**account,"login":"relay.peer","name":"报告接收"}
            old,new=secrets.token_hex(18),secrets.token_hex(19)
            rid=admin.call("/users",{**peer,"password":old})["id"]
            reader=Client().login(peer["login"],old)
            reader.call("/password",{"old":old,"new":new})
            reader.login(peer["login"],new)
            rp=bind(reader,"staff03",reviews=True)
            nodes=[{"key":"data","name":"查收入","kind":"agent","agentId":worker["id"],"skillId":worker["skillId"],
                    "sourceId":sid,"question":q,"needs":[]},
                   {"key":"check","name":"复核","kind":"approval","needs":["data"]},
                   {"key":"send","name":"发报告","kind":"delivery","needs":["check"]}]
            draft={"name":"部门汇总","nodes":nodes,"recipients":[rid]}
            assert user.call("/ai/flows/preflight",draft)["recipients"]==1
            f=user.call("/ai/flows",{"draft":draft})
            p="/ai/flows/"+str(f["id"])
            v=user.call(p+"/publish",{"revision":f["revision"]})
            def start():
                run=user.call(p+"/run",{"version":v["version"],"key":secrets.token_hex(15)})["id"]
                def ticket(client,url):
                    card=delivered(client,url,lambda r:r.get("topic")=="review" and r.get("workflowId")==run)
                    return db(f"select event_key from im_messages where id={card['id']};")
                return run,ticket(admin,ap),ticket(reader,rp)
            run,ticket,other=start()
            def decide(token=ticket,want=200,sender="staff02",action="approve",tamper=False):
                post({"appId":"bot-"+net,"tenant":"corp","sender":sender,"ticket":token,
                      "decision":action,"reason":"已核对"},"decision",want,0,tamper)
            decide(want=403,sender="staff03")
            decide(want=403,tamper=True)
            with ThreadPoolExecutor(3) as pool:
                list(pool.map(lambda _: decide(),range(3)))
            decide(other,409,"staff03")
            decide(want=409,action="reject")
            delivered(user,path,lambda r:r.get("topic")=="report" and r.get("workflowId")==run)
            receipt=delivered(reader,rp,lambda r:r.get("topic")=="report")
            child=receipt["workflowId"]
            assert child!=run and db(f"select count(*) from ai_flow_runs where origin_id={run};")=="1"
            reader.call("/ai/flow-runs/"+str(child))
            reader.call("/ai/flow-runs/"+str(run),want=(403,404))
            expired,old_ticket,_=start()
            db(f"update ai_flow_runs set created_at=now()-interval '25 hours' where id={expired};")
            decide(old_ticket,409)
            admin.call(ap,method="DELETE")
            decide(want=403)
            reader.call("/password",{"old":new,"new":secrets.token_hex(19)})
            reader.call("/ai/flow-runs/"+str(child),want=(401,403,404,409))
            passed("审批卡片验签、转发拒绝、并发去重、双人互斥、超时失效、报告个人链接与撤权")
        if net=="feishu":
            def sent():
                rows=user.call("/ai/triggers/"+str(trigger["id"])+"/events")
                return len(rows)==1 and rows[0]["state"]=="sent"
            wait(sent,limit=15)
        if net!="dingtalk":
            user.call(path,method="DELETE")
            send("已解绑",403)
    user.call("/password",{"old":password,"new":secrets.token_hex(18)})
    send("授权已变",want=(403,409))
    passed("三种内网私聊签名收发，单次配对、拒绝群聊配对、同事件并发去重、按部门统计、仅状态模式、触发器、两种重试和撤权")
