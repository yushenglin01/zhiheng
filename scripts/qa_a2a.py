"""A2A JSON-RPC using real PAT, task state, stream, approval and private peers."""
import json
import secrets
from acceptance import passed, wait


def verify(admin, client, create, chat, writer, local, profile, issuer, key):
    held = create("agents", "peer_held", modelId=profile["id"], skillId=writer["id"], requiresReview=True)
    remote = []
    for alias in ["private_peer", "private_stream"]:
        tool = create("tools", alias, service="zpeer", remote=alias)
        assert admin.call(f"/ai/tools/{tool['id']}/test", {})["ok"]
        skill = create("skills", alias, kind="tool", toolId=tool["id"], template="{{question}}")
        remote.append(create("agents", alias, modelId=local, skillId=skill["id"], requiresReview=True))
    role = admin.call("/system/roles", {"name":"互操作验证","code":"peer_role","active":True,
        "grant":{"scope":"department","clearance":"member","agents":[v["id"] for v in [chat,held,*remote]],
        "codes":["ai:agent:view","ai:agent:run","ai:run:view","ai:developer:view","ai:developer:issue","ai:tool:execute"]}})
    old, fresh = secrets.token_hex(16), secrets.token_hex(16)
    admin.call("/users", {"name":"对端测试","department":"华东运营","roleIds":[role["id"]],"active":True,"password":old,"login":"peer.user"})
    user = client().login("peer.user", old)
    user.call("/password", {"old":old,"new":fresh})
    user.login("peer.user", fresh)
    spec=admin.call("/openapi.json")
    assert not spec["x-interactive"] and "/a2a" in spec["paths"] and "text/event-stream" in spec["paths"]["/a2a"]["post"]["responses"]["200"]["content"]
    user.call("/openapi.json",want=403)
    guest = client()
    assert guest.call("/a2a/card")["skills"] == []
    user.call("/a2a",{},want=401)
    def token():
        t=user.call("/developer/tokens",{"scopes":["agent"],"agentIds":[chat["id"],held["id"]],"days":1,"name":"问答调用"})
        return t["item"]["id"],{"Authorization":"Bearer "+t["token"]}
    tid, headers=token()
    _, other=token()
    card=guest.call("/a2a/card",headers=headers)
    assert card["protocolVersion"]=="0.3.0" and card["capabilities"]["streaming"] and card["url"]=="https://platform.test/api/a2a"
    assert {s["id"] for s in card["skills"]}=={str(chat["id"]),str(held["id"])}
    user.call("/a2a/card",headers=headers,want=401)
    def rpc(method,params,head=headers,stream=False,code=None):
        obj={"jsonrpc":"2.0","method":method,"id":112,"params":params}
        v=guest.call("/a2a",obj,headers=head,raw=stream)
        if stream:
            values=[json.loads(line[6:]) for line in v.decode().splitlines() if line.startswith("data: ")]
            assert values and all(m["id"]==112 and "result" in m for m in values)
            return [m["result"] for m in values]
        assert v["jsonrpc"]=="2.0" and v["id"]==112
        if code:
            assert v["error"]["code"]==code,v
            return
        assert "result" in v,v
        return v["result"]
    def params(emp):
        return {"message":{"kind":"message","role":"user","messageId":secrets.token_hex(12),"parts":[{"kind":"text","text":"回顾联调"}],"metadata":{"skillId":str(emp["id"])}}}
    rpc("unknown",{},code=-32601)
    rpc("message/send",params(remote[0]),code=-32602)
    data=params(chat)
    rpc("message/send",{**data,"configuration":{"pushNotificationConfig":{"url":"invalid"}}},code=-32003)
    bad=params(chat)
    bad["message"]["parts"]=[{"kind":"file","file":{"uri":"invalid"}}]
    rpc("message/send",bad,code=-32602)
    v=rpc("message/send",data)
    assert rpc("message/send",data)["id"]==v["id"]
    req={"id":v["id"]}
    rpc("tasks/get",req,other,code=-32001)
    rpc("tasks/cancel",req,other,code=-32001)
    def done():
        t=rpc("tasks/get",{**req,"historyLength":1})
        if t["status"]["state"] in ("submitted","working"):return
        assert t["status"]["state"]=="completed" and t["history"][0]["messageId"]==data["message"]["messageId"],t
        assert t["artifacts"][0]["parts"][0]["text"]=="信息已收到"
        return True
    wait(done,limit=22)
    rpc("tasks/cancel",req,code=-32002)
    events=rpc("message/stream",params(chat),stream=True)
    assert events[0]["kind"]=="task" and events[-1]["status"]["state"]=="completed",events
    assert "信息已收到" in str(events) and not any(v in str(events) for v in [issuer,key,"peer.user"])
    pending=rpc("message/send",params(held))
    assert pending["metadata"]["awaitingReview"]
    assert rpc("tasks/cancel",{"id":pending["id"]})["status"]["state"]=="canceled"
    user.call(f"/developer/tokens/{tid}",{},"DELETE")
    guest.call("/a2a/card",headers=headers,want=401)
    guest.call("/a2a",{},headers=headers,want=401)
    passed("A2A 最小名片、授权技能、令牌绑定、幂等发送、流式任务、查询取消与吊销")
    for emp in remote:
        job=user.call(f"/ai/agents/{emp['id']}/run",{"key":secrets.token_hex(16),"question":"核对受控调用"})
        assert job["state"]=="pending"
        path="/ai/runs/"+str(job["id"])
        admin.call("/ai/reviews/"+str(job["id"]),{"decision":"approve","reason":"已批准内网互调"})
        def approved():
            v=user.call(path)
            if v["run"]["state"] in ("queued","running","pending"):return
            assert v["run"]["state"]=="succeeded" and v["answer"]["text"]=="来自受控对端的答复", (v["run"]["state"],v["run"].get("detail"))
            return True
        wait(approved,limit=45)
    passed("内网 A2A 工具逐次审批、HTTPS 名片校验、流式制品与异步轮询返回")
