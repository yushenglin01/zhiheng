"""Check opt-in and metadata-only telemetry on the isolated HTTPS collector."""
import secrets
import time
from acceptance import passed, wait


def verify(admin, user, chat, issuer, key):
    p = "/ai/tracing"
    user.call(p,want=403)
    user.call(p+"/test",{"revision":1,"confirm":True},want=403)
    v = admin.call(p)
    assert v["available"] and not v["policy"]["enabled"] and v["stats"]["sent"]==0
    assert key not in str(v) and issuer not in str(v) and "qa-only" not in str(v)
    update={"enabled":True,"confirm":True,"revision":v["policy"]["revision"],"samplePercent":100}
    admin.call(p,update,"PUT",400)
    admin.call(p+"/test",{"revision":1,"confirm":False},want=400)
    admin.call(p+"/test",{"revision":1,"confirm":True})
    admin.call(p,update,"PUT",409)
    update["revision"]=2
    admin.call(p,{**update,"samplePercent":101},"PUT",400)
    admin.call(p,{**update,"confirm":False},"PUT",400)
    active=admin.call(p,update,"PUT")
    assert active["enabled"] and active["since"] and "target" not in active
    def run():
        task=admin.call(f"/ai/agents/{chat['id']}/run",{"key":secrets.token_hex(16),"question":"回顾联调 · 敏感样例不可投递"})
        def done():
            d=admin.call("/ai/runs/"+str(task["id"]))
            if d["run"]["state"] in ("queued","pending","running"):return
            assert d["run"]["state"]=="succeeded"
            return True
        wait(done,limit=20)
    run()
    sent=wait(lambda: admin.call(p)["stats"]["sent"],limit=20)
    disabled=admin.call(p,{**update,"revision":active["revision"],"enabled":False},"PUT")
    assert not disabled["enabled"] and not disabled["since"] and not disabled["checkedAt"]
    run()
    time.sleep(4.4)
    stats=admin.call(p)["stats"]
    assert stats["sent"]==sent and not stats["retry"] and not stats["failed"],stats
    passed("内网追踪测试、未授权拒绝、脱敏字段白名单、启用后接收、关闭后停止发送")
