"""End-to-end authorization checks. Isolated synthetic Compose demo only."""
import csv
import io
import json
import secrets

from acceptance import Client, MODE, YDAY, STAMP, passed, plan, release, spec, wait
from qa import project, settings

if not __debug__ or MODE != "amd64" or settings(MODE)["ZH_MODE"] != "demo" or not project(MODE).startswith("zhiheng-qa-"):
    raise SystemExit("Run against a disposable amd64 demo with assertions enabled")

def check():
    admin = Client().login()
    original = admin.call("/access")
    assert len(original["codes"]) >= 60 and len(original["pages"]) >= 19
    roles = admin.call("/system/roles")
    assert {r["code"] for r in roles if r["builtin"]} == {"admin", "manager", "member"}
    member = Client().login("chen")
    member.call("/system/roles", want=403)
    member.call("/system/settings", want=403)
    member.call("/system/menus", want=403)
    member.call("/users", {}, want=403)
    assert "bi:query:export" not in member.call("/access")["codes"]
    assert "roleIds" not in member.call("/users")[0]
    passed("内置角色、菜单权限码与直接调用管理 API 拒绝")

    def dep(label, parent=None):
        return admin.call("/system/departments", {"name":label+STAMP,"key":label+STAMP,"active":True,"parentId":parent})
    def put(collection, item, want=200):
        return admin.call("/system/"+collection+"/"+str(item["id"]),item,"PUT",want)
    def drop(collection,item,want=200):
        return admin.call("/system/"+collection+"/"+str(item["id"]),{"revision":item["revision"]},"DELETE",want)
    east = dep("东区")
    child = dep("东区一部",east["id"])
    south = dep("南区")
    put("departments",{**east,"parentId":child["id"]},400)
    drop("departments",east,400)
    pos = admin.call("/system/positions",{"code":"p"+STAMP,"name":"分析岗"+STAMP,"active":True})
    menu = admin.call("/system/menus",{"name":"测试组"+STAMP,"sort":65,"visible":True})
    moved = next(m for m in original["menus"] if m["page"]=="explore")
    change = put("menus",{**moved,"parentId":menu["id"],"name":"授权分析"})
    assert any(m["name"]=="授权分析" for m in member.call("/access")["menus"])
    put("menus",moved,409)
    drop("menus",menu,400)
    put("menus",{**moved,"revision":change["revision"]})
    drop("menus",menu)
    opt=admin.call("/system/settings")
    upd=admin.call("/system/settings",{**opt,"notice":"联调"+STAMP},"PUT")
    assert member.call("/access")["site"]["notice"]=="联调"+STAMP
    admin.call("/system/settings",opt,"PUT",409)
    admin.call("/system/settings",{**opt,"revision":upd["revision"]},"PUT")
    passed("部门防环、岗位、菜单重排、系统配置及过期版本拒绝")

    login = "operator"+STAMP
    data = f"日期,部门,账号,销售额,订单量\n{YDAY},{east['key']},{login},20,2\n{YDAY},{east['key']},peer,40,2\n{YDAY},{child['key']},child,70,5\n{YDAY},{south['key']},other,120,6\n"
    source=admin.call("/sources",{"kind":"csv","csv":data,"name":"授权样本"+STAMP})
    sid=source["id"]
    base="/sources/"+str(sid)
    model={**spec(),"ownerField":"c2"}
    release(admin,admin.call(base+"/publish",{"revision":source["revision"],"spec":model}))
    q=plan(sid)
    def role(name,codes,scope="department",keys=None,departments=None,level="member",extra=None,want=200):
        rule={"id":sid,"metrics":keys,"dimensions":[]}
        g={"scope":scope,"clearance":level,"codes":codes,"departments":departments,"selected":True,"sources":[rule],**(extra or {})}
        return admin.call("/system/roles",{"code":name+STAMP,"name":name+STAMP,"grant":g,"active":True},want=want)

    query="bi:query:execute"
    export="bi:query:export"
    ask="bi:ask:execute"
    role("invalid",["system:bogus"],want=400)
    role("missing",[export],want=400)
    role("bad",[query],keys=["unknown"],want=400)
    wide=role("read",[query,ask],"all",["sales"])
    local=role("export",[query,export],"department",["sales","orders"])
    own=role("self",[query,ask],"self",["sales"])
    tree=role("tree",[query],"tree",["sales"])
    selected=role("selected",[query],"selected",["orders"],[south["key"]])
    publisher=role("publisher",["data:metric:view","data:metric:publish"])
    initial=secrets.token_hex(18)
    pw=secrets.token_hex(18)
    dto={"login":login,"department":east["key"],"name":"联调成员","active":True,"roleIds":[wide["id"],local["id"]],"positionIds":[pos["id"]]}
    u=admin.call("/users",{**dto,"password":initial})
    actor=Client().login(login,initial)
    actor.call("/password",{"old":initial,"new":pw})
    actor.login(login,pw)
    drop("roles",wide,400)
    drop("positions",pos,400)
    drop("departments",east,400)
    def total(p=q):
        return actor.call("/query",p)["total"]
    assert total()["sales"]==250
    assert actor.call("/ask",{"sourceId":sid,"question":"昨天销售额"})["result"]["total"]["sales"]==250
    assert total(plan(sid,["sales","orders"]))["sales"]==60
    content=actor.call("/query",{**q,"export":True},raw=True).decode("utf-8-sig")
    assert float(list(csv.reader(io.StringIO(content)))[1][0])==60
    actor.call("/query",plan(sid,["average"]),want=403)
    actor.call("/query",plan(sid,group="c2"),want=403)
    assert [s["id"] for s in actor.call("/sources")["items"]]==[sid]
    actor.call("/query",plan(1,["spend"]),want=403)
    actor.call("/users",want=403)
    actor.call("/reports",want=403)
    assert "bi:query:export" in admin.call(f"/system/effective/{u['id']}")["codes"]
    path_check=f"/system/effective/{u['id']}/check"
    check_plan={"sourceId":sid,"action":query,"metrics":["sales"]}
    actor.call(path_check,check_plan,want=403)
    assert admin.call(path_check,check_plan)["all"]
    for args in [{"action":export},{"metrics":["sales","orders"]}]:
        check_scope=admin.call(path_check,{**check_plan,**args})
        assert check_scope["allowed"] and not check_scope["all"] and check_scope["departments"]==[east["key"]]
        assert not any(k in check_scope for k in ["rows","result","sample","sql"])
    assert not admin.call(path_check,{**check_plan,"metrics":["average"]})["allowed"]
    passed("同一账号全域查 250、部门导出 60、跨角色字段不串权、智能问数与数据源限制")
    def assign(*assigned,limits=None):
        current=actor.user["revision"]
        admin.call("/users/"+str(u["id"]),{**dto,"revision":current,"roleIds":[v["id"] for v in assigned],"limits":limits or {}},"PUT")
        actor.call("/me",want=401)
        actor.login(login,pw)

    assign(own)
    assert total()["sales"]==20
    actor.call("/query",{**q,"export":True},want=403)
    assign(tree)
    assert total()["sales"]==130
    child=put("departments",{**child,"parentId":south["id"]})
    actor.call("/me",want=401)
    actor.login(login,pw)
    assert total()["sales"]==60
    assign(selected)
    assert total(plan(sid,["orders"]))["orders"]==6
    assign(local,limits={"selected":True,"sources":[{"id":sid,"metrics":["sales"],"dimensions":[]}]})
    actor.call("/query",plan(sid,["orders"]),want=403)
    assert total()["sales"]==60
    passed("仅本人 20、部门及下级 130、调岗撤权、指定部门、个人字段限制")

    changed={**local, "grant":{**local["grant"],"codes":[query]}}
    updated=put("roles",changed)
    actor.call("/query",q,want=401)
    actor.login(login,pw)
    actor.call("/query",{**q,"export":True},want=403)
    put("roles",changed,409)
    assign(publisher)
    actor.call("/users",want=403)
    actor.call("/users",{},want=403)
    actor.call("/query",q,want=403)
    actor.call("/sources/1",want=403)
    actor.call(base+"/refresh",{},want=403)
    version=actor.call(base)["source"]["revision"]
    for changes in [{"ownerField":""},{"deptField":"c2","ownerField":"c1"},{"metrics":[{**model["metrics"][2],"level":"member"}]}]:
        actor.call(base+"/publish",{"revision":version,"spec":{**model,**changes}},want=403)
    release(actor,actor.call(base+"/publish",{"revision":version,"spec":model}))
    passed("旧会话即时失效、撤销导出、允许单源发布且禁止管理用户")
    history=admin.call("/events?action=role.grant&q="+local["code"])["items"]
    assert history[0]["hasChange"]
    detail_path="/system/changes/"+str(history[0]["id"])
    member.call(detail_path,want=403)
    changes=admin.call(detail_path)
    assert export in changes["before"]["grant"]["codes"] and export not in changes["after"]["grant"]["codes"]
    event=admin.call("/events?action=user.create&q="+login)["items"][0]
    snapshot=admin.call("/system/changes/"+str(event["id"]))
    assert snapshot["before"] is None and len(snapshot["after"]["roleIds"])==2
    assert not any(k in json.dumps(snapshot).lower() for k in ["password","subject","csrf","cookie",initial,pw])
    passed("试算与实际权限一致、授权变更有前后对照、无认证信息")

    full_report=role("report",[query,"bi:report:view","bi:report:create","bi:report:run"],"department",["sales"])
    assign(full_report)
    report=actor.call("/reports",{"name":"范围复核"+STAMP,"days":1,"runTime":"09:00","targets":[u["id"]],"query":q})
    run_path=f"/reports/{report['id']}/run"
    assert actor.call(run_path,{})["added"]==1
    def delivered():
        return next((v for v in actor.call("/deliveries") if v["reportId"]==report["id"] and v["status"]=="done"),None)
    delivery=wait(delivered)
    delivery_path=f"/deliveries/{delivery['id']}"
    assert actor.call(delivery_path)["total"]["sales"]==60
    assign(full_report,limits={"selected":True,"sources":[]})
    actor.call(delivery_path,want=404)
    actor.call(run_path,{},want=403)
    assert not actor.call("/reports") and not actor.call("/deliveries")
    passed("报表按收件人部门重算，个人范围撤回后历史与手动运行不可访问")

    docs=[admin.call("/documents",{"title":"核准知识"+str(i)+STAMP,"body":"范围核准"+STAMP,"department":department,"level":"member"}) for i,department in enumerate([east["key"],east["key"],south["key"]])]
    docrole=role("doc",["knowledge:document:view","knowledge:document:search"],extra={"documents":[docs[0]["id"],docs[2]["id"]]})
    assign(docrole)
    assert [v["id"] for v in actor.call("/documents")]==[docs[0]["id"]]
    assert [int(v["id"]) for v in actor.call("/search",{"query":"范围核准"+STAMP})["items"]]==[docs[0]["id"]]
    assign(docrole,limits={"documents":[docs[1]["id"]]})
    assert not actor.call("/documents")
    assert not actor.call("/search",{"query":"范围核准"+STAMP,"answer":False})["items"]
    passed("知识库角色与个人文档范围取交集，校验列表和检索")

    delegate=role("delegate",[query,"system:user:view","system:user:grant","system:user:create","system:user:reset","system:role:view","system:role:create","system:role:grant"],extra={"selected":False,"sources":None})
    assign(delegate)
    mine=next(x for x in actor.call("/users") if x["id"]==u["id"])
    actor.call(f"/users/{u['id']}",{**mine,"roleIds":[wide["id"]]},"PUT",400)
    admin_role=next(x for x in roles if x["code"]=="admin")
    for index,item in enumerate([wide,admin_role,delegate]):
        actor.call("/users",{**dto,"login":"test"+str(index)+STAMP,"roleIds":[item["id"]],"password":initial},want=403)
    actor.call("/system/roles",{"name":"非法授权"+STAMP,"code":"h"+STAMP,"active":True,"grant":{"scope":"department","codes":["system:user:view"],"clearance":"member"}},want=403)
    delegated=actor.call("/system/roles",{"name":"基础查询"+STAMP,"code":"b"+STAMP,"active":True,"grant":{"scope":"department","codes":[query],"clearance":"member"}})
    actor.call("/users",{**dto,"login":"reader"+STAMP,"roleIds":[delegated["id"]],"password":initial})
    actor.call("/users",{**dto,"login":"outside"+STAMP,"roleIds":[delegated["id"]],"password":initial,"department":south["key"]},want=403)
    passed("部门授权员能授予本部门子集，不能给自己提权、创建管理员或跨部门授权")
    assign(wide)
    online=admin.call("/system/sessions")
    assert any(i["id"]==u["id"] for i in online) and "cookie" not in str(online)
    admin.call("/system/sessions/"+str(u["id"]),{},"DELETE")
    actor.call("/me",want=401)
    actor.login(login,pw)
    path=f"/system/users/{u['id']}/archive"
    admin.call(path,{"revision":actor.user["revision"]})
    actor.call("/me",want=401)
    actor.call("/login",{"login":login,"password":pw},want=401)
    archived=next(x for x in admin.call("/users") if x["id"]==u["id"])
    assert archived["archived"] and not archived["active"]
    admin.call(path,{"revision":archived["revision"],"restore":True})
    after=next(x for x in admin.call("/users") if x["id"]==u["id"])
    assert not after["active"] and not after["archived"]
    assert admin.call("/system/logins?outcome=denied")["total"]>0
    assert admin.call("/events?action=role.grant")["total"]>0
    passed("强制下线、可恢复归档、登录及授权审计")

if __name__ == "__main__":
    check()
