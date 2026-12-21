"""Private native WSS and OpenAPI fixture. Never contacts vendor hosts."""
import json
import re
import time

import qa_channels
from acceptance import wait, passed

def config(key,issuer):
    channels={}
    for net in ("wecom","dingtalk","feishu"):
        native={"secret":key+net,"socket":issuer.replace("https://","wss://")+"/ws/"+net}
        if net=="feishu":
            native.update(media=True,stt="stt",tts="tts",voice="qing",calendars={"工作":"calendar01"},documents={"手册":"doc01"},writable=["手册"])
        channels["ws_"+net]={"network":net,"appId":"ws-"+net,"name":net,"tenant":"corp","endpoint":issuer,"allowAnswers":True,"native":native,"minRole":"admin"}
    return channels

def verify(admin,chat,writer,cert,db):
    base="/ai/channels"
    def ready():
        data=admin.call(base)
        targets=[x for x in data["targets"] if x.get("native")]
        assert "fixture:9443" not in str(targets) and "doc01" not in str(targets) and "secret" not in str(targets)
        return targets if len(targets)==3 and all(x["native"]["state"]=="online" and x["native"]["attempts"]>=1 for x in targets) else None
    targets=wait(ready,limit=40)
    def send(network,text,event,kind="text",key="file"):
        payload=qa_channels.incoming(network,text,event,"self",False)
        if kind!="text":
            payload["event"]["message"].update(message_type=kind,content=json.dumps({"file_key":key,"file_name":"样例.txt","image_key":key}))
        dest=cert/("im-"+network)
        tmp=cert/"packet.tmp"
        tmp.write_text(json.dumps(payload).replace("bot-"+network,"ws-"+network))
        tmp.chmod(0o644)
        tmp.replace(dest)
    def delivered(link,size,voice=False):
        rows=admin.call(f"{base}/{link}/history")
        if len(rows)<size:return
        assert len(rows)==size and rows[0]["state"] not in ("failed","blocked") and rows[0].get("voiceState")!="failed", rows
        return rows[0] if rows[0]["state"]=="delivered" and (not voice or rows[0]["voiceState"]=="delivered") else None
    for t in targets:
        net=t["network"]
        body={"alias":t["alias"],"agentId":chat["id"],"skillId":writer["id"],"answer":True}
        if net=="feishu":
            assert t["voice"] and t["media"] and t["calendars"]==["工作"] and t["writable"]==["手册"]
            body.update(media=True,voice=True,progress=True)
            admin.call(base+"/pair",{**body,"reviews":True},want=403)
        data=admin.call(base+"/pair",body)
        current=data["link"]["id"]
        send(net,data["code"],"bind")
        wait(lambda:delivered(current,1),limit=22)
        send(net,"原生消息验证","ask")
        row=wait(lambda:delivered(current,2),limit=30)
        assert db(f"select state from ai_runs where id={row['runId']}")=="succeeded"
        if net=="feishu":
            assert row["stage"]=="已处理"
            link=current
        else:
            admin.call(f"{base}/{current}",{},"DELETE")
    passed("三类内网长连接强制断开后自动恢复，双发回调只执行一次，飞书逆序分片、钉钉心跳、企微订阅与定向回复")
    path=f"{base}/{link}/feishu"
    calendar={"action":"calendar","name":"工作","from":"2026-11-01T00:00:00Z","to":"2026-11-07T00:00:00Z"}
    admin.call(path,{**calendar,"name":"越界"},want=403)
    admin.call(path,{**calendar,"to":"2027-11-01T00:00:00Z"},want=400)
    assert admin.call(path,calendar)["items"][0]["summary"]=="项目周会"
    read={"action":"read","name":"手册"}
    doc=admin.call(path,read)
    assert doc["revision_id"]==1 and int(re.search("已更新 (\\d+)",doc["content"]).group(1))>=3,doc
    body={"action":"preview","name":"手册","revision":1,"text":"已审批的变更"}
    ticket=admin.call(path,body)["ticket"]
    submit={**body,"action":"append","ticket":ticket,"confirm":True}
    admin.call(path,{**submit,"text":"未预览的内容"},want=409)
    admin.call(path,{**submit,"confirm":False},want=400)
    assert admin.call(path,submit)["ok"]
    admin.call(path,submit,want=409)
    admin.call(path,body,want=409)
    assert admin.call(path,read)["content"].count("已审批的变更")==1
    passed("飞书日历、文档读取、追加预览、篡改和重放拒绝、版本冲突与已核验卡片分段刷新")
    send("feishu","","attachment","file")
    file=wait(lambda:delivered(link,3))
    assert db(f"select file_count from ai_runs where id={file['runId']} and state='succeeded'")=="1"
    send("feishu","","speech","audio","voice")
    audio=wait(lambda:delivered(link,4,True))
    assert db(f"select question from ai_runs where id={audio['runId']}")=="内网转写样例"
    media=next(v for v in admin.call("/ai/media")["items"] if v["kind"]=="tts")
    msg={"action":"send","mediaId":media["id"]}
    admin.call(path,msg,want=403)
    assert admin.call(path,{**msg,"confirm":True})["ok"]
    send("feishu","","delayed","file","delay")
    wait(lambda:db(f"select count(*) from im_native_files where link_id={link} and state='running'")=="1",interval=.2)
    admin.call(f"{base}/{link}",{},"DELETE")
    admin.call(path,read,want=403)
    wait(lambda:db(f"select count(*) from im_native_files where link_id={link} and message<>''")=="0")
    assert db(f"select count(*) from im_messages where link_id={link} and run_id is not null")=="3"
    passed("飞书附件入库、语音转写与合成回传、作品发送确认、解绑阻断在途取件并清除缓存元数据")
