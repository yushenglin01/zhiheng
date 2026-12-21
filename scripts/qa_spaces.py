"""Tenant isolation, role changes and Rill publication. Requires the disposable QA project."""
from acceptance import Client, MODE, STAMP, YDAY, live, release, spec, plan, wait, passed
from qa_flows import db, prepare
from qa import dc, wait_ready
import copy
import secrets

def in_space(session, space):
    client=copy.copy(session)
    client.api_prefix="/w/"+str(space["id"])
    return client

def ensure(admin,name):
    item=next((s for s in admin.call("/workspaces")["items"] if s["name"]==name),None)
    if not item:
        return admin.call("/workspaces",{"name":name,"description":"隔离测试"})
    path="/workspaces/"+str(item["id"])
    if not item["enabled"]:
        item=admin.call(path+"/status",{"revision":item["revision"],"enabled":True})
    if item["ownerId"]!=admin.user["id"]:
        item=admin.call(path+"/transfer",{"revision":item["revision"],"userId":admin.user["id"]})
    return item

def run():
    a=Client().login()
    other,restrict=prepare(a,"spacemate",["knowledge:document:view","knowledge:document:search"],"department")
    lin=Client().login("lin")
    left=ensure(a,"测试空间甲")
    right=ensure(a,"测试空间乙")
    first,second=in_space(a,left),in_space(a,right)
    guest=in_space(other,left)
    source=live(a)
    path="/workspaces/"+str(left["id"])
    other.call("/workspaces",{"name":"创建失败"},want=403)
    assert not other.call("/workspaces")["items"]
    guest.call("/me",want=403)
    in_space(lin,right).call("/access",want=403)
    assert first.call("/me")["user"]["spaceRole"]=="owner"
    assert second.call("/me")["user"]["spaceRole"]=="owner"
    first.call("/login",{"login":"admin","demo":True},want=403)
    first.call("/users",{},want=403)
    assert "system:user:create" not in first.call("/access")["codes"]
    assert not first.call("/sources")["aliases"]
    def seat(user,role,want=200,**extras):
        nonlocal left
        old=left["revision"]
        out=a.call(path+"/seat",{"revision":old,"login":user.user["login"],"seat":role,**extras},want=want)
        if want==200:
            left=out
            assert out["revision"]==old+1
    seat(other,"viewer")
    a.call(path+"/seat",{"revision":left["revision"]-1,"login":"chen","seat":"member"},want=409)
    assert guest.call("/me")["user"]["spaceRole"]=="viewer"
    assert guest.call("/access")["roles"]==["space_viewer"]
    guest.call("/documents",{"title":"不可写"},want=403)
    other.call(path,want=403)
    assert [s["id"] for s in other.call("/workspaces")["items"]]==[left["id"]]
    assert len(a.call(path)["items"])>=2
    seat(other,"member")
    doc=guest.call("/documents",{"title":"同名知识"+STAMP,"level":"member","department":"华东运营","body":"空间甲的文件"})
    right_doc=second.call("/documents",{"title":"同名知识"+STAMP,"level":"member","department":"华东运营","body":"空间乙的文件"})
    assert right_doc["id"]!=doc["id"] and doc["id"]>1000000000
    assert "空间甲的文件" not in str(second.call("/documents")) and "空间乙的文件" not in str(guest.call("/documents"))
    assert STAMP not in str(a.call("/documents"))
    passed("空间间同名知识独立、成员与只读权限、身份管理隔离、重复版本拒绝")
    def publish(client,amount):
        rows=f"日期,部门,城市,销售额,订单量\n{YDAY},华东运营,杭州,{amount},10\n{YDAY},华南运营,广州,35,3\n"
        x=client.call("/sources",{"kind":"csv","csv":rows,"name":"经营汇总"+STAMP})
        v=release(client,client.call(f"/sources/{x['id']}/publish",{"revision":x["revision"],"spec":spec()}))
        assert v["id"]>1000000000
        return x["id"]
    sid1=publish(first,185)
    sid2=publish(second,79)
    def sale(c,sid):
        return c.call("/query",plan(sid))["total"]["sales"]
    assert sale(first,sid1)==220 and sale(second,sid2)==114 and sale(guest,sid1)==185
    assert not any(x["id"] in (sid1,sid2) for x in a.call("/sources")["items"])
    second.call("/query",plan(sid1),want=(403,404))
    first.call("/query",plan(source["id"]),want=(403,404))
    guest.call("/query",{**plan(sid1),"export":True},want=403)
    assert "zh_qa" not in str(guest.call("/sources"))
    passed("两个独立 Rill 实例同名 CSV 实测，默认空间与跨区 ID 不可见，成员只读本部门")
    custom=first.call("/system/roles",{"code":"lookup"+STAMP,"name":"只查资料"+STAMP,"active":True,
        "grant":{"scope":"department","clearance":"member","codes":["knowledge:document:view"]}})
    seat(other,"custom",400,roleIds=[999])
    seat(other,"custom",roleIds=[custom["id"]])
    assert guest.call("/access")["codes"]==["knowledge:document:view"]
    guest.call("/sources",want=403)
    seat(other,"admin")
    assert guest.call("/me")["user"]["role"]=="admin"
    other.call(path+"/status",{"revision":left["revision"],"enabled":False},want=403)
    assert other.call(path)["owner"] is False
    left=a.call(path+"/transfer",{"revision":left["revision"],"userId":other.user["id"]})
    assert other.call(path)["owner"]
    left=other.call(path+"/transfer",{"revision":left["revision"],"userId":a.user["id"]})
    seat(other,"remove")
    guest.call("/me",want=403)
    assert other.call("/me")["user"]["active"]
    passed("空间自定义角色、管理员边界、转移所有权、移除成员后会话失效")
    seat(other,"member")
    before=guest.call("/me")["user"]["revision"]
    restrict()
    guest=in_space(other,left)
    assert guest.call("/me")["user"]["revision"]>before
    assert db(f"select password from zh_space_{left['id']}.users where id={other.user['id']}")=="!"
    left=a.call(path+"/status",{"revision":left["revision"],"enabled":False})
    first.call("/sources",want=403)
    assert sale(second,sid2)==114
    left=a.call(path+"/status",{"revision":left["revision"],"enabled":True})
    assert sale(first,sid1)==220
    dc(MODE,"restart","app",quiet=True)
    wait_ready(MODE)
    assert sale(first,sid1)==220 and sale(second,sid2)==114 and sale(guest,sid1)==185
    assert live(a)["id"]==source["id"]
    seat(other,"remove")
    passed("全局授权变更刷新空间身份，停用与恢复、独立应用重启后数据与隔离保持")
    # A real space includes persisted data, memberships and an independent Rill catalog.
    path="/workspaces/"+str(right["id"])
    active=a.call(path+"/retirement")
    assert not active["ready"]
    other.call(path+"/retirement",want=403)
    book=second.call("/knowledge/wiki",{"title":"待迁移","focus":"空间","materials":[{"id":right_doc["id"],"revision":right_doc["revision"]}]})
    def enabled(value):
        nonlocal right
        right=a.call(path+"/status",{"revision":right["revision"],"enabled":value})
    def body():
        return {"revision":right["revision"],"name":right["name"],"confirm":True}
    enabled(False)
    blocked=a.call(path+"/retirement")
    assert any(c["name"]=="Wiki 知识库" and c["blocking"] for c in blocked["checks"])
    a.call(path,body(),"DELETE",409)
    enabled(True)
    second.call("/knowledge/wiki/"+str(book["id"]),{"revision":book["revision"]},"DELETE")
    enabled(False)
    report=a.call(path+"/retirement")
    assert report["ready"] and any(not c["blocking"] for c in report["checks"]),report
    a.call(path,{**body(),"revision":1},"DELETE",409)
    a.call(path,{**body(),"name":"别的空间"},"DELETE",409)
    a.call(path,{**body(),"confirm":False},"DELETE",400)
    other.call(path,body(),"DELETE",403)
    right=a.call(path,body(),"DELETE")
    assert right["retiredAt"] and not right["enabled"]
    assert not any(s["id"]==right["id"] for s in a.call("/workspaces")["items"])
    assert any(s["id"]==right["id"] for s in a.call("/workspaces?retired=1")["items"])
    assert not other.call("/workspaces?retired=1")["items"]
    a.call(path,want=404)
    second.call("/me",want=403)
    a.call(path+"/status",{"revision":right["revision"],"enabled":True},want=404)
    other.call(path+"/recover",body(),want=403)
    right=a.call(path+"/recover",body())
    assert not right.get("retiredAt") and not right["enabled"]
    second.call("/me",want=403)
    enabled(True)
    assert sale(first,sid1)==220 and sale(second,sid2)==114
    assert "空间乙的文件" in str(second.call("/documents"))
    passed("空间所有者删除、Wiki 阻断、非所有者拒绝、退役名录隔离、恢复后数据与 Rill 取数保持")

if __name__=="__main__":
    run()
