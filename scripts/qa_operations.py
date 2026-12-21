"""Reversible checks for operational policies on the demo QA schema."""
import datetime
import io
import secrets
import zipfile
from xml.etree import ElementTree as ET

from acceptance import Client,live,passed,wait
from qa_ai import definition,start
from qa_flows import db
from qa_teams import await_state

def run():
    a = Client().login()
    member=Client().login("chen")
    root="/ai/runtime"
    decisions=root+"/decisions"
    recover=root+"/recovery"
    ops=root+"/operations"
    for path in (recover,decisions):member.call(path,want=403)
    today=datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).date().isoformat()
    export={"from":today,"to":today}
    member.call(ops,export,want=403)
    a.call(ops,{"from":"2024-01-01","to":today},want=400)
    a.call(ops,{"from":today,"to":"2100-10-12"},want=400)
    payload=a.call(ops,export,raw=True)
    with zipfile.ZipFile(io.BytesIO(payload)) as book:
        names=[x.attrib["name"] for x in ET.fromstring(book.read("xl/workbook.xml")).iter() if x.tag.endswith("}sheet")]
        assert names==["概览汇总","Token 用量","技能统计","用户统计","用户对话","安全与审计","渠道统计","模型配置","定时任务"],names
        for i in range(1,10):
            xml=book.read(f"xl/worksheets/sheet{i}.xml")
            assert not any(x.tag.endswith("}f") for x in ET.fromstring(xml).iter())
            assert b"Authorization" not in xml and b"Bearer " not in xml
        assert "昨天投放消耗" not in book.read("xl/worksheets/sheet5.xml").decode()
    passed("运营数据工作簿九表、日期限制、隐私默认值、越权拒绝和无活动公式")

    model=next(p["id"] for p in a.call("/ai/models")["items"] if p["code"]=="local")
    skill=next(p["id"] for p in a.call("/ai/skills") if p["code"]=="lookup")
    emp=a.call("/ai/agents",definition("recover",modelId=model,skillId=skill,requiresReview=True))
    jobs=[start(a,emp,"旧的运行")["id"] for _ in range(3)]
    x,y,z=jobs
    # Introduce two simulated lost workers and keep one review pending.
    db(f"update ai_runs set state='running',started_at=now()-interval '110 seconds' where id={x} and state='pending'")
    db(f"update ai_runs set state='running',started_at=now() where id={y} and state='pending'")
    a.call(f"{root}/{y}/stop",{"reason":"请求正常停止"})
    assert db(f"select state from ai_runs where id={y}")=="running"
    assert {x,y,z}&{v["id"] for v in a.call(recover)["candidates"]}=={x}
    db(f"update ai_runs set stop_requested_at=now()-interval '18 seconds' where id={y} and state='running'")
    a.call(recover,{"ids":[x,x],"reason":"重复"},want=400)
    result=a.call(recover,{"ids":jobs,"reason":"执行器超时"})
    assert result=={"recovered":[x,y],"skipped":1},result
    assert a.call(recover,{"ids":jobs,"reason":"重放"})["skipped"]==3
    assert {x,y}<={e["runId"] for e in a.call(recover)["events"]}
    a.call(f"{root}/{z}/stop",{"reason":"退出测试"})
    passed("超时筛选、请求停止宽限期、重复与混合批次、显式回收和留痕")

    def policy():
        return next(x for x in a.call(decisions)["policies"] if x["scenario"]=="goal")
    original = policy()
    def set_mode(mode,threshold=85):
        old=policy()
        record={**old,"mode":mode,"threshold":threshold}
        a.call(decisions,record,"PUT")
        a.call(decisions,record,"PUT",409)
        return old["revision"]+1
    e=next(x for x in a.call("/ai/agents")["items"] if x["code"]=="analyst")
    task={"title":"核对投放","question":"昨天投放消耗","sourceId":live(a)["id"],"agentId":e["id"],"skillId":e["skillId"]}
    check={"kind":"json","slot":"daily","fields":["spend"]}
    try:
        for mode,limit,state,reason in [("shadow",85,"completed","shadow"),("active",95,"completed","low"),("active",85,"inspect","applied")]:
            v=set_mode(mode,limit)
            b=a.call("/ai/goals",dict(title="策略核对",goal="统计消耗",tasks=[task],checks=[check],key=secrets.token_hex(14)))
            path=f"/ai/goals/{b['id']}"
            b=await_state(a,path,state)
            def sampled():
                return any(x["scenario"]=="goal" and x["revision"]==v and x["reason"]==reason and x["proposed"]=="inspect" and x["effective"]==("inspect" if state=="inspect" else "accepted") for x in a.call(decisions)["events"])
            wait(sampled,limit=15)
            if state=="inspect":
                a.call(path+"/action",dict(action="accept",step=1,revision=b["revision"]))
                await_state(a,path,"completed")
    finally:
        set_mode(original["mode"],original["threshold"])
    passed("策略试算无副作用、场景启用、低置信度回退、冲突保护与原设置恢复")

if __name__=="__main__":
    run()
