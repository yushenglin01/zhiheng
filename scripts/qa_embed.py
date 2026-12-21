"""Bounded browser grants, replay safety and revoked session checks for isolated demo."""
import secrets
from concurrent.futures import ThreadPoolExecutor
from acceptance import Client, live, passed, wait

def verify(mode):
    admin=Client(mode).login()
    public=Client(mode)
    base="/ai/embeds"
    chat="/embedded-chat/ops"
    def send(ticket,op="check",want=200,**body):
        return public.call(chat+"/"+op,{"ticket":ticket,**body},want=want)
    editor=Client(mode).login("chen")
    editor.call(base,want=403)
    assert admin.call(base)["sites"][0]["alias"]=="ops"
    roster=admin.call(base+"/options")["items"]
    agent=next(x for x in roster if x["code"]=="analyst")
    opts={"alias":"ops","agentId":agent["id"],"skillId":agent["skillId"],"sourceId":live(admin)["id"]}
    admin.call(base,{**opts,"alias":"missing"},want=403)
    admin.call(base,{**opts,"sourceId":None},want=403)
    admin.call(base,{**opts,"agentId":0},want=400)
    token=admin.call(base,opts)["token"]
    listed=admin.call(base)
    assert token not in str(listed) and listed["grants"][0]["active"] and "digest" not in str(listed).lower()
    assert send(token)["expiresAt"]
    admin.call(chat+"/check",{"ticket":token},want=403)
    public.call(chat+"/check",{"ticket":token},want=403,headers={"Origin":"http://127.0.0.1:8729"})
    public.call("/embedded-chat/unbound/check",{"ticket":token},want=403)
    send("ze_"+secrets.token_hex(32),want=403)
    def result(ticket,run):
        def read():
            v=send(ticket,"read",runId=run)
            if v["state"] in ("queued","running"):return
            assert v["state"]=="succeeded" and "消耗" in v["text"] and set(v)=={"id","state","text"},v
            return v
        wait(read)
    payload={"key":secrets.token_hex(14),"question":"昨天投放消耗"}
    with ThreadPoolExecutor(3) as pool:
        ids=list(pool.map(lambda i:send(token,"send",**payload)["id"],range(3)))
    assert len(set(ids))==1
    run=ids[0]
    send(token,"send",409,**{**payload,"question":"换问题"})
    result(token,run)
    other=admin.call(base,opts)["token"]
    send(other,"read",404,runId=run)
    send(other,"send",409,key=secrets.token_hex(14),question="按渠道呢",previousId=run)
    send(other,"send",400,sourceId=999,**payload)
    follow=send(token,"send",key=secrets.token_hex(14),question="按渠道呢",previousId=run)
    result(token,follow["id"])
    send(other,"close")
    send(other,want=403)
    admin.call(base+"/"+str(listed["grants"][0]["id"]),{},method="DELETE")
    send(token,"read",403,runId=run)
    token=admin.call(base,opts)["token"]
    admin.call("/logout",{})
    send(token,want=403)
    passed("内嵌对话的独立短授权、两轮 Rill、并发幂等、来源和会话隔离、双端撤销和登录退出")


def verify_private(admin,user,client,employee,writer,bot,skill):
    import base64
    public=client()
    base="/ai/embeds"
    def post(grant,op,want=200,**body):
        return public.call("/embedded-chat/ops/"+op,{"ticket":grant["token"],**body},want=want)
    opts={"alias":"ops","agentId":employee["id"],"skillId":writer["id"]}
    upload={"name":"手册.txt","data":base64.b64encode("渠道附件验证".encode()).decode()}
    request={"files":[upload],"key":secrets.token_hex(18),"question":"概括附件","consent":True}
    plain=user.call(base,opts)
    post(plain,"send",403,**request)
    grant=user.call(base,{**opts,"attachments":True})
    post(grant,"send",400,**{**request,"consent":False})
    job=post(grant,"send",**request)
    assert post(grant,"send",**request)==job
    post(grant,"send",409,**{**request,"files":[{**upload,"name":"其他.txt"}]})
    def finish(g,j):
        row=post(g,"read",runId=j["id"])
        if row["state"] in ("pending","queued","running"):return
        assert row["state"]=="succeeded",row
        return row
    row=wait(lambda:finish(grant,job))
    assert len(row["files"])==1 and "data" not in row["files"][0] and "text" not in row["files"][0]
    file={"runId":job["id"],"fileId":row["files"][0]["id"]}
    assert post(grant,"file",**file)==upload
    post(plain,"file",404,**file)
    post(grant,"file",404,**{**file,"fileId":98761})
    post(grant,"close")
    post(grant,"file",403,**file)
    post(plain,"close")
    passed("嵌入聊天单文件授权、二次确认、附件摘要幂等、跨授权拒绝和撤销后拒绝下载")
    tool={"alias":"ops","agentId":bot["id"],"skillId":skill["id"],"tools":True}
    user.call(base,{**tool,"reviews":True},want=403)
    user.call(base,{**tool,"tools":False},want=403)
    author=user.call(base,tool)
    reviewer=admin.call(base,{**tool,"reviews":True})
    foreign=admin.call(base,{**tool,"reviews":True,"alias":"hr"})
    def queue(grant):return base+"/"+str(grant["id"])+"/reviews"
    def ask():
        job=post(author,"send",key=secrets.token_hex(18),question="工单 317")
        assert post(author,"read",runId=job["id"])["state"]=="pending"
        return job
    job=ask()
    pid=str(job["id"])
    assert not admin.call(queue(foreign)+"?site=hr")
    admin.call(queue(reviewer)+"?site=hr",want=403)
    user.call(queue(reviewer)+"?site=ops",want=403)
    entry=admin.call(queue(reviewer)+"?site=ops")[0]
    assert entry["id"]==job["id"] and entry["input"]=="工单 317"
    approve={"decision":"approve","reason":"同意本次查询"}
    admin.call(queue(foreign)+"/"+pid+"?site=hr",approve,want=403)
    path=queue(reviewer)+"/"+pid+"?site=ops"
    admin.call(path,{**approve,"reuse":{"scope":"employee","minutes":2,"count":1}},want=400)
    admin.call(path,approve)
    admin.call(path,approve,want=409)
    assert wait(lambda:finish(author,job))["text"].endswith("审核中")
    second=ask()
    admin.call(queue(reviewer)+"/"+str(second["id"])+"?site=ops",{"decision":"reject","reason":"本轮不执行"})
    assert post(author,"read",runId=second["id"])["state"]=="rejected"
    own=post(reviewer,"send",key=secrets.token_hex(18),question="工单 317")
    assert not admin.call(queue(reviewer)+"?site=ops")
    admin.call(queue(reviewer)+"/"+str(own["id"])+"?site=ops",approve,want=403)
    post(reviewer,"close")
    admin.call(queue(reviewer)+"?site=ops",want=403)
    post(author,"close")
    passed("门户工具审批限定同站、同员工和同技能，异人单次批准和驳回，拒绝自批、复用和撤权后操作")
