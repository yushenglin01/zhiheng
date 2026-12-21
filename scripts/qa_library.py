"""Opt-in organization inheritance and a private/shared skill library on synthetic QA."""
from acceptance import Client, STAMP, passed
from qa_ai import definition, start, finish

def check():
    admin,member=Client().login(),Client().login("chen")
    for path in ["library","defaults"]:
        member.call("/ai/"+path,want=403)
    builtins=[x for x in admin.call("/ai/library") if x.get("builtin")]
    assert len(builtins)==6
    assert all(t["issues"] or t["available"] for t in builtins)
    base=admin.call("/ai/defaults")
    lookup=next(s for s in admin.call("/ai/skills") if s["code"]=="lookup")
    writer=next(s for s in admin.call("/ai/skills") if s["code"]=="writer")
    v=next(s for s in builtins if s["name"]=="数据分析师")["employee"]
    p={**v,**definition("delegate"),"bindings":{"inheritModel":True,"skills":"inherit","knowledge":"inherit","tools":"off","guides":[{"title":"业务流程","body":"模拟手册"}]}}
    a=admin.call("/ai/agents",p)
    assert a["modelId"]==base["modelId"]
    d=admin.call("/ai/defaults",{**base,"skills":[lookup["id"]],"knowledge":"local"},"PUT")
    assert d["changed"]>=1
    def read():return next(x for x in admin.call("/ai/agents")["items"] if x["id"]==a["id"])
    now=read()
    assert now["bindings"]["scope"]=="local" and now["extraSkills"]==[lookup["id"]] and now["revision"]==2
    admin.call("/ai/defaults",base,"PUT",409)
    admin.call("/ai/defaults",{**d["defaults"],"skills":[writer["id"]]},"PUT",400)
    assert read()==now and admin.call("/ai/defaults")==d["defaults"]
    assert finish(admin,start(admin,a,"投放 ROI 如何计算？",skillId=lookup["id"]))["answer"]["evidence"]["items"]
    passed("组织默认继承、禁用、冲突回滚与知识来源限定")
    t=admin.call(f"/ai/agents/{a['id']}/template",{"name":"共享复核"+STAMP,"description":"测试","revision":2,"shared":True})
    def template():return next(x for x in admin.call("/ai/library") if x["id"]==t["id"])
    assert "guides" not in template()["employee"]["bindings"] and template()["available"]
    assert not any(x["id"]==t["id"] for x in admin.call("/ai/templates"))
    admin.call("/ai/defaults",{**base,"revision":d["defaults"]["revision"]},"PUT")
    assert template()["employee"]["extraSkills"]==base["skills"]
    clone=admin.call("/ai/agents",{**template()["employee"],**definition("recruit")})
    admin.call(f"/ai/templates/{t['id']}",{},"DELETE")
    assert clone["id"]!=a["id"] and clone["bindings"]["skills"]=="inherit"
    for item in [read(),clone]:
        admin.call(f"/ai/agents/{item['id']}",{**{k:item[k] for k in a},"bindings":{},"extraSkills":[]},"PUT")
    passed("六个内置岗位、手册隔离、组织模板实时引用、复用和下架")

if __name__=="__main__":
    check()
