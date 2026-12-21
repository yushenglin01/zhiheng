"""First deployment only. No public claim endpoint and no implicit access."""
from acceptance import passed, wait

def verify(Client, admin, initial, fresh):
    phase=admin.call("/me")
    assert phase["setup"]=="initialize" and phase["user"]["mustChange"]
    Client().call("/setup",{},want=401)
    duplicate=Client().login("admin",initial)
    admin.call("/setup",want=403)
    admin.call("/setup/probe",{"confirm":True},want=403)
    body={"old":initial,"new":fresh,"title":"知衡验收","name":"初始管理员"}
    admin.call("/setup",{**body,"title":" "},want=400)
    admin.call("/setup",{**body,"old":"wrong-initial"},want=400)
    admin.call("/setup",{**body,"new":initial},want=400)
    assert admin.call("/me")["setup"]=="initialize"
    admin.call("/setup",body)
    duplicate.call("/me",want=401)
    Client().call("/login",{"login":"admin","password":initial},want=401)
    admin.login("admin",fresh)
    phase=admin.call("/me")
    assert phase["setup"]=="guide" and phase["user"]["name"]=="初始管理员" and not phase["user"]["mustChange"]
    assert admin.call("/access")["site"]["title"]=="知衡验收"
    admin.call("/setup",body,want=403)
    stats=admin.call("/setup")
    assert stats["published"]==0 and stats["enabled"] and stats["registered"]>=stats["enabled"]
    assert set(stats)=={"ready","published","registered","enabled","reachable","profiles"}
    admin.call("/setup/probe",{"confirm":False},want=400)
    def check():
        result=admin.call("/setup/probe",{"confirm":True},want=(200,409))
        return result if "reachable" in result else None
    assert wait(check,limit=10)["reachable"]>0
    admin.call("/setup/finish",{})
    admin.call("/setup/finish",{},want=409)
    assert admin.call("/me")["setup"]==""
    passed("新库管理员初始化、错误回滚、旧会话和口令失效、内网模型引导、一次性完成")
